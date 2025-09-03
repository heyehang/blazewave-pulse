package blazewavepulse

import (
	"testing"
	"time"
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

	// Test initial state
	if ring.rp != ring.wp {
		t.Error("New ring should have rp == wp")
	}

	msg, err := ring.Set()
	if err != nil {
		t.Fatalf("Set() failed: %v", err)
	}
	if msg == nil {
		t.Fatal("Set() should return a proto")
	}

	// Ring should still be empty before SetAdv
	if ring.rp != ring.wp {
		t.Error("Ring should still be empty after Set() (before SetAdv)")
	}

	ring.SetAdv()
	// Now there should be one proto
	if ring.wp-ring.rp != 1 {
		t.Errorf("Expected wp-rp=1, got %d", ring.wp-ring.rp)
	}

	msg, err = ring.Get()
	if err != nil {
		t.Fatalf("Get() failed: %v", err)
	}
	if msg == nil {
		t.Fatal("Get() should return a proto")
	}

	ring.GetAdv()
	// Ring should be empty again
	if ring.rp != ring.wp {
		t.Error("Ring should be empty after GetAdv()")
	}
}

func TestRingFull(t *testing.T) {
	ring := NewRing(2)

	_, err := ring.Set()
	if err != nil {
		t.Fatalf("First Set() failed: %v", err)
	}
	ring.SetAdv()

	_, err = ring.Set()
	if err != nil {
		t.Fatalf("Second Set() failed: %v", err)
	}
	ring.SetAdv()

	// Ring should be full now
	if ring.wp-ring.rp != ring.num {
		t.Errorf("Ring should be full, wp-rp=%d, num=%d", ring.wp-ring.rp, ring.num)
	}

	_, err = ring.Set()
	if err != ErrRingFull {
		t.Errorf("Expected ErrRingFull, got %v", err)
	}
}

func TestRingEmpty(t *testing.T) {
	ring := NewRing(2)

	_, err := ring.Get()
	if err != ErrRingEmpty {
		t.Errorf("Expected ErrRingEmpty, got %v", err)
	}

	msg, err := ring.Set()
	if err != nil {
		t.Fatalf("Set() failed: %v", err)
	}
	ring.SetAdv()

	readMsg, err := ring.Get()
	if err != nil {
		t.Fatalf("Get() failed: %v", err)
	}
	if readMsg != msg {
		t.Error("Read proto should be the same as written proto")
	}
}

func TestRingReset(t *testing.T) {
	ring := NewRing(4)

	_, _ = ring.Set()
	ring.SetAdv()
	_, _ = ring.Set()
	ring.SetAdv()

	if ring.wp-ring.rp != 2 {
		t.Errorf("Expected wp-rp=2, got %d", ring.wp-ring.rp)
	}

	ring.Reset()

	if ring.rp != 0 || ring.wp != 0 {
		t.Error("Ring should be reset to rp=0, wp=0")
	}
	if ring.rp != ring.wp {
		t.Error("Ring should be empty after reset")
	}
}

func TestRingConcurrent(t *testing.T) {
	ring := NewRing(1000)
	done := make(chan bool)

	// Start multiple producers
	for i := 0; i < 5; i++ {
		go func() {
			for j := 0; j < 100; j++ {
				if _, err := ring.Set(); err == nil {
					ring.SetAdv()
				}
				time.Sleep(time.Microsecond)
			}
			done <- true
		}()
	}

	// Start multiple consumers
	for i := 0; i < 3; i++ {
		go func() {
			for j := 0; j < 200; j++ {
				if _, err := ring.Get(); err == nil {
					ring.GetAdv()
				}
				time.Sleep(time.Microsecond)
			}
			done <- true
		}()
	}

	// Wait for all goroutines to complete
	for i := 0; i < 8; i++ {
		<-done
	}

	// Verify final state
	t.Logf("Final state: rp=%d, wp=%d, used=%d", ring.rp, ring.wp, ring.wp-ring.rp)
}
