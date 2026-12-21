package blazewavepulse

import (
	"context"
	"errors"
	"net"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/heyehang/blazewave/v2"
)

func startPulseServer(t *testing.T, bwp *BlazeWavePulse) (string, *http.Server) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = bwp.HandleRequest(w, r)
	})}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() {
		_ = srv.Close()
		bwp.Stop()
	})
	return ln.Addr().String(), srv
}

func waitPulseSessions(t *testing.T, bwp *BlazeWavePulse, n int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for bwp.GetSessionCount() < n && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if bwp.GetSessionCount() != n {
		t.Fatalf("sessions = %d, want %d", bwp.GetSessionCount(), n)
	}
}

func TestOnBinaryMessageDispatch(t *testing.T) {
	config := DefaultConfig()
	config.HeartbeatInterval = 0
	config.HeartbeatTimeout = 0
	bwp := NewBlazeWavePulse(config)
	got := make(chan *Proto, 1)
	bwp.OnBinaryMessage(func(ctx context.Context, session *Session, proto *Proto) error {
		copied := &Proto{Version: proto.Version, Operation: proto.Operation, Sequence: proto.Sequence, Body: append([]byte(nil), proto.Body...)}
		got <- copied
		return nil
	})
	addr, _ := startPulseServer(t, bwp)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, _, err := blazewave.Dial(ctx, "ws://"+addr+"/", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	waitPulseSessions(t, bwp, 1)

	payload := createValidPayload(1, 2, 3, []byte("inbound"))
	if err := conn.Write(ctx, blazewave.MessageBinary, payload); err != nil {
		t.Fatal(err)
	}
	select {
	case msg := <-got:
		if msg.Sequence != 3 || string(msg.Body) != "inbound" {
			t.Fatalf("got %+v", msg)
		}
	case <-ctx.Done():
		t.Fatal("binary handler was not called")
	}
}

func TestOnPingPongAndErrorDispatch(t *testing.T) {
	config := DefaultConfig()
	config.HeartbeatInterval = 0
	config.HeartbeatTimeout = 0
	bwp := NewBlazeWavePulse(config)
	var pings, pongs, errs atomic.Int32
	bwp.OnPing(func(ctx context.Context, session *Session, payload []byte) error {
		pings.Add(1)
		return nil
	})
	bwp.OnPong(func(ctx context.Context, session *Session, payload []byte) error {
		pongs.Add(1)
		return nil
	})
	bwp.OnError(func(ctx context.Context, session *Session, err error) error {
		errs.Add(1)
		return nil
	})
	addr, _ := startPulseServer(t, bwp)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, _, err := blazewave.Dial(ctx, "ws://"+addr+"/", nil)
	if err != nil {
		t.Fatal(err)
	}
	waitPulseSessions(t, bwp, 1)
	go func() {
		for {
			if _, _, err := conn.Read(ctx); err != nil {
				return
			}
		}
	}()
	if err := conn.Ping(ctx); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for pings.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if pings.Load() == 0 {
		t.Fatal("ping handler was not called")
	}
	if err := conn.WriteControl(ctx, 10, []byte("pong")); err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(2 * time.Second)
	for pongs.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if pongs.Load() == 0 {
		t.Fatal("pong handler was not called")
	}
	_ = conn.CloseNow()
	deadline = time.Now().Add(2 * time.Second)
	for bwp.GetSessionCount() > 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
}

func TestOnErrorDispatch(t *testing.T) {
	config := DefaultConfig()
	config.HeartbeatInterval = 0
	config.HeartbeatTimeout = 0
	bwp := NewBlazeWavePulse(config)
	got := make(chan error, 1)
	bwp.OnError(func(ctx context.Context, session *Session, err error) error {
		got <- err
		return nil
	})
	bwp.OnBinaryMessage(func(ctx context.Context, session *Session, proto *Proto) error {
		return nil
	})
	addr, _ := startPulseServer(t, bwp)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, _, err := blazewave.Dial(ctx, "ws://"+addr+"/", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	waitPulseSessions(t, bwp, 1)
	if err := conn.Write(ctx, blazewave.MessageBinary, []byte("short")); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-got:
		if err == nil {
			t.Fatal("error handler received a nil error")
		}
	case <-ctx.Done():
		t.Fatal("error handler was not called")
	}
}

func TestOnBinaryMessageRejectsShortPayload(t *testing.T) {
	config := DefaultConfig()
	config.HeartbeatInterval = 0
	config.HeartbeatTimeout = 0
	bwp := NewBlazeWavePulse(config)
	var handled atomic.Int32
	bwp.OnBinaryMessage(func(ctx context.Context, session *Session, proto *Proto) error {
		handled.Add(1)
		return nil
	})
	addr, _ := startPulseServer(t, bwp)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, _, err := blazewave.Dial(ctx, "ws://"+addr+"/", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	waitPulseSessions(t, bwp, 1)
	if err := conn.Write(ctx, blazewave.MessageBinary, []byte("short")); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for bwp.GetSessionCount() > 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if handled.Load() != 0 {
		t.Fatal("short payload reached the binary handler")
	}
	if bwp.GetSessionCount() != 0 {
		t.Fatal("short payload left the session open")
	}
}

func TestOnBinaryMessageHandlerErrorClosesSession(t *testing.T) {
	config := DefaultConfig()
	config.HeartbeatInterval = 0
	config.HeartbeatTimeout = 0
	bwp := NewBlazeWavePulse(config)
	bwp.OnBinaryMessage(func(ctx context.Context, session *Session, proto *Proto) error {
		return errors.New("handler failed")
	})
	addr, _ := startPulseServer(t, bwp)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, _, err := blazewave.Dial(ctx, "ws://"+addr+"/", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	waitPulseSessions(t, bwp, 1)
	payload := createValidPayload(1, 2, 3, []byte("inbound"))
	if err := conn.Write(ctx, blazewave.MessageBinary, payload); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for bwp.GetSessionCount() > 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if bwp.GetSessionCount() != 0 {
		t.Fatal("handler error left the session open")
	}
}

func TestSendBinaryOverAdapter(t *testing.T) {
	config := DefaultConfig()
	config.HeartbeatInterval = 0
	config.HeartbeatTimeout = 0
	bwp := NewBlazeWavePulse(config)
	addr, _ := startPulseServer(t, bwp)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, _, err := blazewave.Dial(ctx, "ws://"+addr+"/", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	waitPulseSessions(t, bwp, 1)

	var session *Session
	for _, s := range bwp.GetAllSessions() {
		session = s
		break
	}
	if session == nil {
		t.Fatal("missing session")
	}
	if err := session.SendBinary(ctx, 1, 9, 11, []byte("direct")); err != nil {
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
	if msg.Sequence != 11 || string(msg.Body) != "direct" {
		t.Fatalf("got seq=%d body=%q", msg.Sequence, msg.Body)
	}

	adapter, ok := session.conn.(*blazewaveConnAdapter)
	if !ok {
		t.Fatal("session conn is not the adapter")
	}
	if err := adapter.WriteFrames(ctx, nil); err != nil {
		t.Fatal(err)
	}
	one := encodeBroadcastFrame(1, 9, 12, []byte("one"))
	if err := adapter.WriteFrame(ctx, one.bytes()); err != nil {
		t.Fatal(err)
	}
	releaseRef(one.buf)
	two := encodeBroadcastFrame(1, 9, 13, []byte("two"))
	three := encodeBroadcastFrame(1, 9, 14, []byte("three"))
	if err := adapter.WriteFrames(ctx, [][]byte{two.bytes(), three.bytes()}); err != nil {
		t.Fatal(err)
	}
	releaseRef(two.buf)
	releaseRef(three.buf)
	for _, seq := range []int32{12, 13, 14} {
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

func TestCloseSessionAndRangeParallel(t *testing.T) {
	bwp := New()
	bwp.CloseSession("missing")
	left := createTestSession("left", nil)
	right := createTestSession("right", nil)
	bwp.manager.Put(left.key, left)
	bwp.manager.Put(right.key, right)

	var seen atomic.Int32
	bwp.manager.RangeParallel(func(session *Session) {
		seen.Add(1)
	})
	if seen.Load() != 2 {
		t.Fatalf("RangeParallel visited %d", seen.Load())
	}

	bwp.CloseSession(left.key)
	if _, ok := bwp.GetSession(left.key); ok {
		t.Fatal("closed session stayed registered")
	}
}

func TestHandleRequestOnConnectError(t *testing.T) {
	config := DefaultConfig()
	config.HeartbeatInterval = 0
	config.HeartbeatTimeout = 0
	bwp := NewBlazeWavePulse(config)
	bwp.OnConnect(func(ctx context.Context, session *Session) error {
		return errors.New("reject")
	})
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = bwp.HandleRequestWithProperties(w, r, map[string]struct{}{"vip": {}}, map[string]any{"role": "admin"})
	})}
	go func() { _ = srv.Serve(ln) }()
	defer srv.Close()
	defer bwp.Stop()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, _, err := blazewave.Dial(ctx, "ws://"+ln.Addr().String()+"/", nil)
	if err == nil {
		defer conn.CloseNow()
		_, _, _ = conn.Read(ctx)
	}
	deadline := time.Now().Add(time.Second)
	for bwp.GetSessionCount() > 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if bwp.GetSessionCount() != 0 {
		t.Fatalf("rejected connect left %d sessions", bwp.GetSessionCount())
	}
}

func TestEnqueueHelpers(t *testing.T) {
	session := &Session{outbound: NewRing(4), done: make(chan struct{})}
	if err := session.enqueueShared(1, 2, 3, []byte("shared")); err != nil {
		t.Fatal(err)
	}
	if err := session.enqueue(1, 2, 4, []byte("plain")); err != nil {
		t.Fatal(err)
	}
	firstFrame, err := session.outbound.Peek(0)
	if err != nil {
		t.Fatal(err)
	}
	first, err := decodeOutFrame(firstFrame)
	if err != nil {
		t.Fatal(err)
	}
	if first.Sequence != 3 || string(first.Body) != "shared" {
		t.Fatalf("first = %+v", first)
	}
	var dst [1]outFrame
	session.outbound.take(dst[:])
	releaseRef(dst[0].buf)
	secondFrame, err := session.outbound.Peek(0)
	if err != nil {
		t.Fatal(err)
	}
	second, err := decodeOutFrame(secondFrame)
	if err != nil {
		t.Fatal(err)
	}
	if second.Sequence != 4 || string(second.Body) != "plain" {
		t.Fatalf("second = %+v", second)
	}
}

func TestSessionFromConnMisses(t *testing.T) {
	bwp := New()
	if _, ok := bwp.sessionFromConn(nil); ok {
		t.Fatal("nil conn should miss")
	}
	bwp.removeSession(nil)
	if defaultRingSlots.idle(8) < 0 {
		t.Fatal("idle count should stay non-negative")
	}
	if defaultBufs.idle(0) < 0 {
		t.Fatal("body idle count should stay non-negative")
	}
}

func TestAdapterAddrsAndClose(t *testing.T) {
	config := DefaultConfig()
	config.HeartbeatInterval = 0
	config.HeartbeatTimeout = 0
	bwp := NewBlazeWavePulse(config)
	addr, _ := startPulseServer(t, bwp)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, _, err := blazewave.Dial(ctx, "ws://"+addr+"/", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	waitPulseSessions(t, bwp, 1)

	var session *Session
	for _, s := range bwp.GetAllSessions() {
		session = s
		break
	}
	adapter, ok := session.conn.(*blazewaveConnAdapter)
	if !ok {
		t.Fatal("session conn is not the adapter")
	}
	if adapter.RemoteAddr() == "" || adapter.LocalAddr() == "" {
		t.Fatalf("adapter addrs = %q %q", adapter.RemoteAddr(), adapter.LocalAddr())
	}
	if err := adapter.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestWriteMessagesSharedWires(t *testing.T) {
	config := DefaultConfig()
	config.HeartbeatInterval = 0
	config.HeartbeatTimeout = 0
	bwp := NewBlazeWavePulse(config)
	addr, _ := startPulseServer(t, bwp)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, _, err := blazewave.Dial(ctx, "ws://"+addr+"/", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	waitPulseSessions(t, bwp, 1)

	var session *Session
	for _, s := range bwp.GetAllSessions() {
		session = s
		break
	}
	adapter, ok := session.conn.(*blazewaveConnAdapter)
	if !ok {
		t.Fatal("session conn is not the adapter")
	}

	wire1 := encodeBroadcastFrame(1, 2, 21, []byte("one"))
	wire2 := encodeBroadcastFrame(1, 2, 22, []byte("two"))
	defer releaseRef(wire1.buf)
	defer releaseRef(wire2.buf)
	if err := adapter.WriteFrames(ctx, [][]byte{wire1.bytes(), wire2.bytes()}); err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{"one", "two"} {
		_, payload, err := conn.Read(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var msg Proto
		if err := msg.ReadBinary(payload); err != nil {
			t.Fatal(err)
		}
		if msg.Sequence != int32(21+i) || string(msg.Body) != want {
			t.Fatalf("got seq=%d body=%q", msg.Sequence, msg.Body)
		}
	}

	shared := make([][]byte, maxCoalesceFrames+1)
	frames := make([]outFrame, len(shared))
	for i := range shared {
		frames[i] = encodeBroadcastFrame(1, 2, int32(30+i), []byte("s"))
		shared[i] = frames[i].bytes()
	}
	if err := adapter.WriteFrames(ctx, shared); err != nil {
		t.Fatal(err)
	}
	for i := range frames {
		releaseRef(frames[i].buf)
		_, payload, err := conn.Read(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var msg Proto
		if err := msg.ReadBinary(payload); err != nil {
			t.Fatal(err)
		}
		if msg.Sequence != int32(30+i) {
			t.Fatalf("shared seq = %d, want %d", msg.Sequence, 30+i)
		}
	}
}
