package blazewavepulse

import (
	"testing"
)

func TestNewRing(t *testing.T) {
	ring := NewRing(8)
	if ring == nil {
		t.Fatal("NewRing(8) should not return nil")
	}
	if ring.num != 8 {
		t.Errorf("Expected size 8, got %d", ring.num)
	}

	ring = NewRing(0)
	if ring == nil {
		t.Error("NewRing(0) should not return nil")
	}

	ring = NewRing(-1)
	if ring == nil {
		t.Error("NewRing(-1) should not return nil")
	}
}

func TestRingInit(t *testing.T) {
	ring := &Ring{}

	ring.Init(16)
	if ring.num != 16 {
		t.Errorf("Expected size 16, got %d", ring.num)
	}

	ring.Init(10)
	if ring.num != 16 {
		t.Errorf("Expected size 16 for input 10, got %d", ring.num)
	}

	ring.Init(15)
	if ring.num != 16 {
		t.Errorf("Expected size 16 for input 15, got %d", ring.num)
	}
}

func TestRingBasicOperations(t *testing.T) {
	ring := NewRing(4)

	if ring.Size() != 0 {
		t.Error("New ring should be empty")
	}

	if _, err := ring.Push(outFrame{n: 1}); err != nil {
		t.Fatalf("Push() failed: %v", err)
	}
	if ring.Size() != 1 {
		t.Errorf("Expected size 1, got %d", ring.Size())
	}

	got, err := ring.Peek(0)
	if err != nil {
		t.Fatalf("Peek() failed: %v", err)
	}
	if got.n != 1 {
		t.Fatal("Peek() should return the queued frame")
	}

	var dst [1]outFrame
	if n := ring.take(dst[:]); n != 1 {
		t.Fatalf("take = %d", n)
	}
	if ring.Size() != 0 {
		t.Error("Ring should be empty after take")
	}
}

func TestRingFull(t *testing.T) {
	ring := NewRing(2)

	if _, err := ring.Push(outFrame{n: 1}); err != nil {
		t.Fatalf("First Push() failed: %v", err)
	}
	if _, err := ring.Push(outFrame{n: 2}); err != nil {
		t.Fatalf("Second Push() failed: %v", err)
	}
	if ring.Size() != ring.Capacity() {
		t.Errorf("Ring should be full, size=%d, num=%d", ring.Size(), ring.Capacity())
	}
	if _, err := ring.Push(outFrame{n: 3}); err != ErrRingFull {
		t.Errorf("Expected ErrRingFull, got %v", err)
	}
}

func TestRingEmpty(t *testing.T) {
	ring := NewRing(2)

	if _, err := ring.Peek(0); err != ErrRingEmpty {
		t.Errorf("Expected ErrRingEmpty, got %v", err)
	}

	frame := outFrame{n: 7}
	if _, err := ring.Push(frame); err != nil {
		t.Fatalf("Push() failed: %v", err)
	}
	got, err := ring.Peek(0)
	if err != nil {
		t.Fatalf("Peek() failed: %v", err)
	}
	if got.n != frame.n {
		t.Error("Read frame should be the same as written frame")
	}
}

func TestRingReset(t *testing.T) {
	ring := NewRing(4)

	_, _ = ring.Push(outFrame{n: 1})
	_, _ = ring.Push(outFrame{n: 2})

	if ring.Size() != 2 {
		t.Errorf("Expected size 2, got %d", ring.Size())
	}

	ring.Reset()

	if ring.Size() != 0 {
		t.Error("Ring should be empty after reset")
	}
}

func TestRingConcurrent(t *testing.T) {
	const n = 1000
	ring := NewRing(n)
	done := make(chan struct{})
	errCh := make(chan error, 1)

	go func() {
		defer close(done)
		for i := 0; i < n; i++ {
			if _, err := ring.Push(outFrame{n: int32(i + 1)}); err != nil {
				errCh <- err
				return
			}
		}
	}()

	for got := 0; got < n; got++ {
		frame, err := ring.Peek(0)
		if err != nil {
			got--
			continue
		}
		if frame.n != int32(got+1) {
			t.Fatalf("n = %d, want %d", frame.n, got+1)
		}
		var dst [1]outFrame
		ring.take(dst[:])
	}
	<-done
	select {
	case err := <-errCh:
		t.Fatal(err)
	default:
	}
	if ring.Size() != 0 {
		t.Fatalf("ring size = %d, want 0", ring.Size())
	}
}
