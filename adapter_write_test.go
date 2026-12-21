package blazewavepulse

import (
	"context"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/heyehang/blazewave/v2"
)

func TestAdapterBroadcastWritesSharedFrame(t *testing.T) {
	config := DefaultConfig()
	config.HeartbeatInterval = 0
	config.HeartbeatTimeout = 0
	bwp := NewBlazeWavePulse(config)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = bwp.HandleRequest(w, r)
	})}
	go func() { _ = srv.Serve(ln) }()
	defer srv.Close()
	defer bwp.Stop()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, _, err := blazewave.Dial(ctx, "ws://"+ln.Addr().String()+"/", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()

	deadline := time.Now().Add(2 * time.Second)
	for bwp.GetSessionCount() < 1 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if bwp.GetSessionCount() != 1 {
		t.Fatalf("sessions = %d", bwp.GetSessionCount())
	}

	body := []byte("adapter-broadcast")
	if err := bwp.Broadcast(context.Background(), &Proto{Version: 1, Operation: 1, Sequence: 7, Body: body}); err != nil {
		t.Fatal(err)
	}
	_, payload, err := conn.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var msg Proto
	if err := msg.ReadBinary(payload); err != nil {
		t.Fatal(err)
	}
	if msg.Sequence != 7 || string(msg.Body) != string(body) {
		t.Fatalf("got seq=%d body=%q", msg.Sequence, msg.Body)
	}

	if err := bwp.Broadcast(context.Background(), &Proto{Version: 1, Operation: 1, Sequence: 8, Body: body}); err != nil {
		t.Fatal(err)
	}
	if err := bwp.Broadcast(context.Background(), &Proto{Version: 1, Operation: 1, Sequence: 9, Body: body}); err != nil {
		t.Fatal(err)
	}
	for _, seq := range []int32{8, 9} {
		_, payload, err = conn.Read(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if err := msg.ReadBinary(payload); err != nil {
			t.Fatal(err)
		}
		if msg.Sequence != seq {
			t.Fatalf("seq = %d, want %d", msg.Sequence, seq)
		}
	}
}

func TestWritePoolSubmitOverflow(t *testing.T) {
	pool := &writePool{workers: 1}
	pool.start()
	block := make(chan struct{})
	started := make(chan struct{})
	ring := NewRing(4)
	if _, err := ring.Push(encodeBroadcastFrame(1, 1, 1, []byte("x"))); err != nil {
		t.Fatal(err)
	}
	conn := &mockConnInterface{writeFunc: func(ctx context.Context, messageType int, data []byte) error {
		select {
		case <-started:
		default:
			close(started)
		}
		<-block
		return nil
	}}
	session := &Session{
		done:     make(chan struct{}),
		exited:   make(chan struct{}),
		outbound: ring,
		conn:     conn,
		engine:   fallbackEngine,
	}
	session.bindConn(conn)
	session.writeState.Store(writeQueued)
	pool.submit(session)
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("worker did not start")
	}
	for i := 0; i < minWriteQueue+8; i++ {
		pool.submit(&Session{done: make(chan struct{}), outbound: NewRing(2)})
	}
	close(block)
	close(session.done)
	for i := 0; i < 8; i++ {
		done := make(chan struct{})
		close(done)
		pool.submit(&Session{done: done, exited: make(chan struct{}), outbound: NewRing(2)})
	}
}

func TestAdapterFrameHelpers(t *testing.T) {
	config := DefaultConfig()
	config.HeartbeatInterval = 0
	config.HeartbeatTimeout = 0
	bwp := NewBlazeWavePulse(config)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = bwp.HandleRequest(w, r)
	})}
	go func() { _ = srv.Serve(ln) }()
	defer srv.Close()
	defer bwp.Stop()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, _, err := blazewave.Dial(ctx, "ws://"+ln.Addr().String()+"/", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()

	deadline := time.Now().Add(2 * time.Second)
	var session *Session
	for time.Now().Before(deadline) {
		for _, s := range bwp.GetAllSessions() {
			session = s
			break
		}
		if session != nil {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if session == nil {
		t.Fatal("missing session")
	}
	adapter, ok := session.conn.(*blazewaveConnAdapter)
	if !ok {
		t.Fatal("session conn is not the blazewave adapter")
	}
	if adapter.RemoteAddr() == "" || adapter.LocalAddr() == "" {
		t.Fatal("adapter addresses are empty")
	}
	if err := adapter.SetWriteDeadline(time.Time{}); err != nil {
		t.Fatal(err)
	}
	body := []byte("adapter-frame")
	wire := encodeBroadcastFrame(1, 1, 11, body)
	if err := adapter.WriteFrame(context.Background(), wire.bytes()); err != nil {
		t.Fatal(err)
	}
	wire2 := encodeBroadcastFrame(1, 1, 12, body)
	if err := adapter.WriteFrames(context.Background(), [][]byte{wire.bytes(), wire2.bytes()}); err != nil {
		t.Fatal(err)
	}
	releaseRef(wire.buf)
	releaseRef(wire2.buf)
	for _, seq := range []int32{11, 11, 12} {
		_, payload, err := conn.Read(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var msg Proto
		if err := msg.ReadBinary(payload); err != nil {
			t.Fatal(err)
		}
		if msg.Sequence != seq {
			t.Fatalf("seq = %d, want %d", msg.Sequence, seq)
		}
	}
}

func TestSlowWriteArmsAndClearsDeadline(t *testing.T) {
	mockConn := newMockConn()
	release := make(chan struct{})
	mockConn.writeFunc = func(ctx context.Context, messageType int, data []byte) error {
		<-release
		return nil
	}
	req, _ := http.NewRequest(http.MethodGet, "/ws", nil)
	session := newSessionWithConfig(mockConn, req, nil, nil, DefaultConfig().SessionConfig, nil, nil)
	if err := session.SendBinary(context.Background(), 1, 1, 1, []byte("slow")); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(time.Second)
	for session.writeStarted.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(2 * time.Millisecond)
	}
	if session.writeStarted.Load() == 0 {
		t.Fatal("write did not start")
	}
	time.Sleep(1100 * time.Millisecond)
	armed := mockConn.deadlineCalls.Load()
	if armed == 0 {
		t.Fatal("watchdog did not arm a write deadline")
	}
	close(release)
	deadline = time.Now().Add(time.Second)
	for session.writeStarted.Load() != 0 && time.Now().Before(deadline) {
		time.Sleep(2 * time.Millisecond)
	}
	cleared := mockConn.deadlineCalls.Load()
	if cleared <= armed {
		t.Fatalf("deadline calls after clear = %d, armed = %d", cleared, armed)
	}
	session.Close()
	session.waitExit()
}

func TestSlowSessionMovesToSlowPool(t *testing.T) {
	mockConn := newMockConn()
	req, _ := http.NewRequest(http.MethodGet, "/ws", nil)
	session := newSessionWithConfig(mockConn, req, nil, nil, DefaultConfig().SessionConfig, nil, nil)
	session.slow.Store(true)
	frame := encodeBroadcastFrame(1, 1, 1, []byte("slow-pool"))
	if _, err := session.outbound.Push(frame); err != nil {
		t.Fatal(err)
	}
	session.writeState.Store(writeQueued)
	session.engine = fallbackEngine
	fallbackEngine.start()
	fallbackEngine.main.submit(session)
	deadline := time.Now().Add(time.Second)
	for len(mockConn.GetWriteHistory()) == 0 && time.Now().Before(deadline) {
		time.Sleep(2 * time.Millisecond)
	}
	if len(mockConn.GetWriteHistory()) == 0 {
		t.Fatal("slow pool did not write")
	}
	session.Close()
	session.waitExit()
}

func TestHealthyWriteSkipsDeadlineClear(t *testing.T) {
	mockConn := newMockConn()
	req, _ := http.NewRequest(http.MethodGet, "/ws", nil)
	session := newSessionWithConfig(mockConn, req, nil, nil, DefaultConfig().SessionConfig, nil, nil)
	if err := session.SendBinary(context.Background(), 1, 1, 1, []byte("ok")); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(time.Second)
	for len(mockConn.GetWriteHistory()) == 0 && time.Now().Before(deadline) {
		time.Sleep(2 * time.Millisecond)
	}
	if len(mockConn.GetWriteHistory()) == 0 {
		t.Fatal("write did not complete")
	}
	if calls := mockConn.deadlineCalls.Load(); calls != 0 {
		t.Fatalf("healthy write touched the deadline %d times", calls)
	}
	session.Close()
	session.waitExit()
}
