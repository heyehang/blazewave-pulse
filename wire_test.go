package blazewavepulse

import (
	"bytes"
	"testing"
)

func TestEncodeBroadcastWireRoundTrip(t *testing.T) {
	body := []byte("hello-wire")
	frame := encodeBroadcastFrame(1, 2, 3, body)
	defer releaseRef(frame.buf)
	wire := frame.bytes()
	if len(wire) < 2 {
		t.Fatal("short wire")
	}
	hdrLen := 2
	payload := wire[hdrLen:]
	var msg Proto
	if err := msg.ReadBinary(payload); err != nil {
		t.Fatal(err)
	}
	if msg.Version != 1 || msg.Operation != 2 || msg.Sequence != 3 {
		t.Fatalf("header = %+v", msg)
	}
	if !bytes.Equal(msg.Body, body) {
		t.Fatalf("body = %q", msg.Body)
	}
}

func TestEncodeBroadcastWireLargePayload(t *testing.T) {
	body := bytes.Repeat([]byte("a"), 200)
	frame := encodeBroadcastFrame(1, 1, 1, body)
	defer releaseRef(frame.buf)
	wire := frame.bytes()
	if wire[1] != 126 {
		t.Fatalf("header len marker = %d", wire[1])
	}
	var msg Proto
	if err := msg.ReadBinary(wire[4:]); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(msg.Body, body) {
		t.Fatalf("body len = %d", len(msg.Body))
	}
}

func TestWirePoolReusesAfterRelease(t *testing.T) {
	first := encodeBroadcastFrame(1, 1, 1, []byte("abcd"))
	key := first.buf
	releaseRef(first.buf)
	second := encodeBroadcastFrame(1, 1, 1, []byte("wxyz"))
	if second.buf != key {
		t.Fatal("wire buffer was not reused from the free list")
	}
	releaseRef(second.buf)
}

func TestPooledWireMetaReleaseReusesBuffer(t *testing.T) {
	first := encodeBroadcastFrame(1, 1, 1, []byte("abcd"))
	key := first.buf
	retainRef(first.buf)
	releaseRef(first.buf)
	if first.buf.refs.Load() != 1 {
		t.Fatal("shared wire returned before the last writer")
	}
	releaseRef(first.buf)
	second := encodeBroadcastFrame(1, 1, 1, []byte("wxyz"))
	if second.buf != key {
		t.Fatal("wire buffer was not reused from the free list")
	}
	releaseRef(second.buf)
}

func TestOversizedWireAcquireRelease(t *testing.T) {
	n := bodyClassSize(bodyClasses-1) + 8
	buf := defaultBufs.acquire(n)
	if buf == nil || len(buf.alloc) != n || buf.class >= 0 {
		t.Fatalf("oversized acquire class=%v", buf)
	}
	releaseRef(buf)
	if defaultBufs.acquire(0) != nil {
		t.Fatal("zero acquire should miss")
	}
}

func TestPooledWireMetaReusesObject(t *testing.T) {
	first := encodeBroadcastFrame(1, 1, 1, []byte("abcd"))
	meta := first.buf
	releaseRef(first.buf)
	second := encodeBroadcastFrame(1, 1, 1, []byte("wxyz"))
	if second.buf != meta {
		t.Fatal("wire meta was not reused from the free list")
	}
	releaseRef(second.buf)
}

func TestClonePooledBodyEmptyAndNil(t *testing.T) {
	msg := &Proto{}
	msg.Init(1, 1, 1, nil)
	if msg.Body != nil {
		t.Fatal("nil body should stay nil")
	}
	msg.Init(1, 1, 1, []byte{})
	if len(msg.Body) != 0 {
		t.Fatal("empty body should stay empty")
	}
	retainRef(nil)
	releaseRef(nil)
}
