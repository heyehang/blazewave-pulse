package blazewavepulse

import (
	"context"
	"net/http"
	"testing"
)

func TestBroadcastPartialFailureReleasesRefs(t *testing.T) {
	bwp := New()
	defer bwp.Stop()
	ok := &Session{key: "ok", outbound: NewRing(4), done: make(chan struct{})}
	full := &Session{key: "full", outbound: NewRing(1), done: make(chan struct{})}
	if _, err := full.outbound.Push(encodeBroadcastFrame(1, 1, 0, []byte("held"))); err != nil {
		t.Fatal(err)
	}
	bwp.manager.Put(ok.key, ok)
	bwp.manager.Put(full.key, full)

	if err := bwp.Broadcast(context.Background(), &Proto{Version: 1, Operation: 1, Sequence: 1, Body: []byte("x")}); err == nil {
		t.Fatal("expected ring full")
	}
	frame, err := ok.outbound.Peek(0)
	if err != nil {
		t.Fatal(err)
	}
	if frame.buf.refs.Load() != 1 {
		t.Fatalf("ok refs = %d", frame.buf.refs.Load())
	}
}

func TestCloseReleasesQueuedFrames(t *testing.T) {
	req, _ := http.NewRequest(http.MethodGet, "/ws", nil)
	session := newSessionWithConfig(newMockConn(), req, nil, nil, DefaultConfig().SessionConfig, nil, nil)
	if err := session.SendBinary(context.Background(), 1, 1, 1, []byte("left")); err != nil {
		t.Fatal(err)
	}
	session.Close()
	session.waitExit()
	if session.outbound.Capacity() != 0 {
		t.Fatalf("capacity after close = %d", session.outbound.Capacity())
	}
}

func TestGrowMigratesFrameRefs(t *testing.T) {
	ring := NewGrowingRing(2, 8)
	first := encodeBroadcastFrame(1, 1, 1, []byte("a"))
	second := encodeBroadcastFrame(1, 1, 2, []byte("b"))
	if _, err := ring.Push(first); err != nil {
		t.Fatal(err)
	}
	if _, err := ring.Push(second); err != nil {
		t.Fatal(err)
	}
	third := encodeBroadcastFrame(1, 1, 3, []byte("c"))
	if _, err := ring.Push(third); err != nil {
		t.Fatal(err)
	}
	if ring.Capacity() != 4 {
		t.Fatalf("capacity = %d", ring.Capacity())
	}
	got, err := ring.Peek(0)
	if err != nil {
		t.Fatal(err)
	}
	if got.buf != first.buf || got.buf.refs.Load() != 1 {
		t.Fatalf("migrated buf refs = %d", got.buf.refs.Load())
	}
	ring.Release()
	if first.buf.refs.Load() != 0 || second.buf.refs.Load() != 0 || third.buf.refs.Load() != 0 {
		t.Fatal("release did not drop migrated refs")
	}
}
