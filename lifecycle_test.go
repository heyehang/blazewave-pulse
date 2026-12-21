package blazewavepulse

import (
	"bytes"
	"context"
	"errors"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/heyehang/blazewave/v2"
)

func TestSendBinaryOwnsBody(t *testing.T) {
	session := &Session{
		outbound: NewRing(4),
		done:     make(chan struct{}),
	}
	body := []byte("hello")
	if err := session.SendBinary(context.Background(), 1, 1, 1, body); err != nil {
		t.Fatal(err)
	}
	body[0] = 'x'
	frame, err := session.outbound.Peek(0)
	if err != nil {
		t.Fatal(err)
	}
	msg, err := decodeOutFrame(frame)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(msg.Body, []byte("hello")) {
		t.Fatalf("ring kept caller memory: %q", msg.Body)
	}
}

func TestRingFullIsCounted(t *testing.T) {
	stats := &runtimeStats{}
	session := &Session{
		outbound: NewRing(1),
		done:     make(chan struct{}),
		stats:    stats,
	}
	if err := session.SendBinary(context.Background(), 1, 1, 1, []byte("a")); err != nil {
		t.Fatal(err)
	}
	err := session.SendBinary(context.Background(), 1, 1, 2, []byte("b"))
	if !errors.Is(err, ErrRingFull) {
		t.Fatalf("err = %v", err)
	}
	if stats.ringFull.Load() != 1 {
		t.Fatalf("ring full = %d", stats.ringFull.Load())
	}
}

func TestWriteErrorClosesSession(t *testing.T) {
	mockConn := newMockConn()
	mockConn.writeFunc = func(ctx context.Context, messageType int, data []byte) error {
		return errors.New("write failed")
	}
	req, _ := http.NewRequest(http.MethodGet, "/ws", nil)
	config := DefaultConfig().SessionConfig
	config.WriteLoopSleepDuration = time.Millisecond
	stats := &runtimeStats{}
	session := newSessionWithConfig(mockConn, req, nil, nil, config, stats, nil)
	if err := session.SendBinary(context.Background(), 1, 1, 1, []byte("a")); err != nil {
		t.Fatal(err)
	}
	select {
	case <-session.done:
	case <-time.After(time.Second):
		t.Fatal("write error did not close the session")
	}
	if stats.writeErrors.Load() == 0 {
		t.Fatal("write error was not counted")
	}
	session.waitExit()
}

func TestDispatchDisconnectRemovesSession(t *testing.T) {
	bwp := New()
	called := false
	bwp.OnDisconnect(func(ctx context.Context, session *Session) error {
		called = true
		if _, ok := bwp.GetSession(session.Key()); !ok {
			t.Fatal("session was removed before the handler")
		}
		return nil
	})

	session := createTestSession("session-1", nil)
	bwp.manager.Put(session.key, session)
	conn := &blazewave.Conn{Metadata: blazewave.NewMetadata()}
	conn.Metadata.Set(sessionKey, session.key)

	if err := bwp.dispatchDisconnect(context.Background(), conn); err != nil {
		t.Fatal(err)
	}
	if !called {
		t.Fatal("disconnect handler was not called")
	}
	if _, ok := bwp.GetSession(session.key); ok {
		t.Fatal("session still registered")
	}
	if stats := bwp.Stats(); stats.Sessions != 0 {
		t.Fatalf("sessions = %d", stats.Sessions)
	}
}

func TestDispatchCloseRemovesSessionAfterHandler(t *testing.T) {
	bwp := New()
	sawSession := false
	bwp.OnClose(func(ctx context.Context, session *Session, code blazewave.StatusCode, reason string) error {
		sawSession = true
		if code != blazewave.StatusNormalClosure || reason != "bye" {
			t.Fatalf("close = %d %q", code, reason)
		}
		return nil
	})
	session := createTestSession("session-close", nil)
	bwp.manager.Put(session.key, session)
	conn := &blazewave.Conn{Metadata: blazewave.NewMetadata()}
	conn.Metadata.Set(sessionKey, session.key)

	if err := bwp.dispatchClose(context.Background(), conn, blazewave.StatusNormalClosure, "bye"); err != nil {
		t.Fatal(err)
	}
	if !sawSession {
		t.Fatal("close handler was not called")
	}
	if _, ok := bwp.GetSession(session.key); ok {
		t.Fatal("session still registered")
	}
}

func TestBroadcastDoesNotAliasBody(t *testing.T) {
	bwp := New()
	left := &Session{key: "left", outbound: NewRing(4), done: make(chan struct{})}
	right := &Session{key: "right", outbound: NewRing(4), done: make(chan struct{})}
	bwp.manager.Put(left.key, left)
	bwp.manager.Put(right.key, right)

	body := []byte("hello")
	err := bwp.Broadcast(context.Background(), &Proto{Version: 1, Operation: 1, Sequence: 1, Body: body})
	if err != nil {
		t.Fatal(err)
	}
	body[0] = 'x'

	for _, session := range []*Session{left, right} {
		frame, err := session.outbound.Peek(0)
		if err != nil {
			t.Fatal(err)
		}
		msg, err := decodeOutFrame(frame)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(msg.Body, []byte("hello")) {
			t.Fatalf("%s body = %q", session.key, msg.Body)
		}
	}
}

func TestCloseAllSessions(t *testing.T) {
	bwp := New()
	session := createTestSession("close-all", nil)
	bwp.manager.Put(session.key, session)
	bwp.CloseAllSessions()
	if bwp.GetSessionCount() != 0 {
		t.Fatalf("sessions = %d", bwp.GetSessionCount())
	}
}

func TestStopClosesSessions(t *testing.T) {
	bwp := New()
	req, _ := http.NewRequest(http.MethodGet, "/ws", nil)
	config := DefaultConfig().SessionConfig
	config.WriteLoopSleepDuration = time.Millisecond
	session := newSessionWithConfig(newMockConn(), req, nil, nil, config, bwp.stats, bwp.engine)
	bwp.manager.Put(session.key, session)

	bwp.Stop()
	if bwp.GetSessionCount() != 0 {
		t.Fatalf("sessions = %d", bwp.GetSessionCount())
	}
	select {
	case <-session.exited:
	case <-time.After(time.Second):
		t.Fatal("write loop did not exit")
	}
}

func TestClearAllSessionsCloses(t *testing.T) {
	bwp := New()
	session := createTestSession("clear-me", nil)
	bwp.manager.Put(session.key, session)
	bwp.ClearAllSessions()
	if bwp.GetSessionCount() != 0 {
		t.Fatalf("sessions = %d", bwp.GetSessionCount())
	}
	select {
	case <-session.done:
	default:
		t.Fatal("session was not closed")
	}
}

func TestHeartbeatClosesSilentPeer(t *testing.T) {
	config := DefaultConfig()
	config.HeartbeatInterval = 80 * time.Millisecond
	config.HeartbeatTimeout = 200 * time.Millisecond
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

	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	silent, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer silent.Close()
	_, err = silent.Write([]byte("GET / HTTP/1.1\r\nHost: " + ln.Addr().String() + "\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\nSec-WebSocket-Version: 13\r\n\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	_ = silent.SetReadDeadline(time.Now().Add(time.Second))
	buf := make([]byte, 1024)
	if _, err := silent.Read(buf); err != nil {
		t.Fatal(err)
	}
	_ = silent.SetReadDeadline(time.Time{})

	alive, _, err := blazewave.Dial(ctx, "ws://"+ln.Addr().String()+"/", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer alive.Close(blazewave.StatusNormalClosure, "")
	go func() {
		for {
			if _, _, err := alive.Read(ctx); err != nil {
				return
			}
		}
	}()

	deadline := time.Now().Add(2 * time.Second)
	for bwp.GetSessionCount() < 2 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if bwp.GetSessionCount() != 2 {
		t.Fatalf("sessions = %d", bwp.GetSessionCount())
	}

	deadline = time.Now().Add(8 * time.Second)
	for bwp.GetSessionCount() > 1 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if bwp.GetSessionCount() != 1 {
		t.Fatalf("silent peer still connected, sessions = %d", bwp.GetSessionCount())
	}
}

func TestWriteStallFailsNewMessages(t *testing.T) {
	mockConn := newMockConn()
	release := make(chan struct{})
	mockConn.writeFunc = func(ctx context.Context, messageType int, data []byte) error {
		<-release
		return nil
	}
	req, _ := http.NewRequest(http.MethodGet, "/ws", nil)
	config := DefaultConfig().SessionConfig
	config.WriteStallLimit = 150 * time.Millisecond
	stats := &runtimeStats{}
	session := newSessionWithConfig(mockConn, req, nil, nil, config, stats, nil)
	if err := session.SendBinary(context.Background(), 1, 1, 1, []byte("a")); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(time.Second)
	for session.writeStarted.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(2 * time.Millisecond)
	}
	if session.writeStarted.Load() == 0 {
		t.Fatal("write loop did not start the blocked write")
	}
	time.Sleep(20 * time.Millisecond)
	if err := session.SendBinary(context.Background(), 1, 1, 2, []byte("b")); err != nil {
		t.Fatalf("brief stall rejected a message: %v", err)
	}
	select {
	case <-session.done:
		t.Fatal("brief stall closed the session")
	default:
	}

	time.Sleep(200 * time.Millisecond)
	err := session.SendBinary(context.Background(), 1, 1, 3, []byte("c"))
	if !errors.Is(err, ErrWriteStalled) {
		t.Fatalf("err = %v", err)
	}
	if stats.writeStalled.Load() != 1 {
		t.Fatalf("write stalled = %d", stats.writeStalled.Load())
	}
	select {
	case <-session.done:
	case <-time.After(time.Second):
		t.Fatal("long stall did not close the session")
	}
	close(release)
	session.waitExit()
}

func TestStopAfterPeerClose(t *testing.T) {
	bwp := NewBlazeWavePulse(DefaultConfig())
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = bwp.HandleRequest(w, r)
	})}
	go func() { _ = srv.Serve(ln) }()
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, _, err := blazewave.Dial(ctx, "ws://"+ln.Addr().String()+"/", nil)
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for bwp.GetSessionCount() != 1 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if bwp.GetSessionCount() != 1 {
		t.Fatalf("sessions = %d", bwp.GetSessionCount())
	}
	if err := conn.Close(blazewave.StatusNormalClosure, ""); err != nil {
		t.Fatal(err)
	}
	stopped := make(chan struct{})
	go func() {
		bwp.Stop()
		close(stopped)
	}()
	select {
	case <-stopped:
	case <-time.After(3 * time.Second):
		t.Fatal("Stop deadlocked while the peer close was tearing the session down")
	}
}
