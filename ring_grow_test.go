package blazewavepulse

import (
	"testing"
)

func TestGrowingRingDoublesAndReuses(t *testing.T) {
	ring := NewGrowingRing(2, 8)
	fillRing(t, ring, 2)
	if ring.Capacity() != 2 {
		t.Fatalf("capacity = %d", ring.Capacity())
	}

	idleBefore := defaultRingSlots.idle(4)
	if _, err := ring.Push(outFrame{n: 3}); err != nil {
		t.Fatal(err)
	}
	if ring.Capacity() != 4 {
		t.Fatalf("grown capacity = %d", ring.Capacity())
	}
	if ring.Grows() != 1 {
		t.Fatalf("grows = %d", ring.Grows())
	}
	if defaultRingSlots.idle(2) < 1 {
		t.Fatal("old slot array was not returned to the free list")
	}

	for i := 0; i < 3; i++ {
		got, err := ring.Peek(0)
		if err != nil {
			t.Fatal(err)
		}
		if got.n != int32(i+1) {
			t.Fatalf("n = %d, want %d", got.n, i+1)
		}
		var dst [1]outFrame
		ring.take(dst[:])
	}
	if ring.Capacity() != 2 {
		t.Fatalf("shrunk capacity = %d", ring.Capacity())
	}

	fillRing(t, ring, 2)
	if _, err := ring.Push(outFrame{n: 3}); err != nil {
		t.Fatal(err)
	}
	if defaultRingSlots.news.Load() == 0 && idleBefore == 0 {
		t.Fatal("expected the pool to serve the second growth")
	}
	if ring.Capacity() != 4 {
		t.Fatalf("second growth capacity = %d", ring.Capacity())
	}
	ring.Release()
}

func TestGrowingRingStopsAtMax(t *testing.T) {
	ring := NewGrowingRing(2, 4)
	fillRing(t, ring, 4)
	if ring.Capacity() != 4 {
		t.Fatalf("capacity = %d", ring.Capacity())
	}
	if _, err := ring.Push(outFrame{n: 5}); err != ErrRingFull {
		t.Fatalf("err = %v", err)
	}
	if ring.Capacity() != 4 {
		t.Fatalf("capacity grew past max: %d", ring.Capacity())
	}
	ring.Release()
}

func TestGrowingRingCopiesOnGrow(t *testing.T) {
	ring := NewGrowingRing(2, 8)
	fillRing(t, ring, 2)

	held, err := ring.Peek(0)
	if err != nil {
		t.Fatal(err)
	}
	if held.n != 1 {
		t.Fatalf("held n = %d", held.n)
	}

	if _, err := ring.Push(outFrame{n: 3}); err != nil {
		t.Fatal(err)
	}
	got, err := ring.Peek(0)
	if err != nil {
		t.Fatal(err)
	}
	if got.n != 1 {
		t.Fatalf("first slot moved: %d", got.n)
	}
	var dst [3]outFrame
	if n := ring.take(dst[:]); n != 3 {
		t.Fatalf("take = %d", n)
	}
	if dst[0].n != 1 || dst[1].n != 2 || dst[2].n != 3 {
		t.Fatalf("copied frames = %d %d %d", dst[0].n, dst[1].n, dst[2].n)
	}
	ring.Release()
}

func TestBufPoolReusesAfterRelease(t *testing.T) {
	first := defaultBufs.acquire(4)
	key := first
	releaseRef(first)
	second := defaultBufs.acquire(4)
	if second != key {
		t.Fatal("buffer was not reused from the free list")
	}
	releaseRef(second)
}

func TestSharedBufReleasedByLastWriter(t *testing.T) {
	buf := defaultBufs.acquire(6)
	retainRef(buf)
	releaseRef(buf)
	if buf.refs.Load() != 1 {
		t.Fatal("shared buffer returned before the last writer")
	}
	releaseRef(buf)
	if buf.refs.Load() != 0 {
		t.Fatal("shared buffer stayed live after the last writer")
	}
}

func fillRing(t *testing.T, ring *Ring, n int) {
	t.Helper()
	for i := 0; i < n; i++ {
		if _, err := ring.Push(outFrame{n: int32(i + 1)}); err != nil {
			t.Fatalf("Push %d: %v", i, err)
		}
	}
}
