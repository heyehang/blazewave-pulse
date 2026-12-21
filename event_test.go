package blazewavepulse

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/heyehang/blazewave/v2"
)

func TestMessagePool(t *testing.T) {
	t.Run("GetAndPutMessage", func(t *testing.T) {
		// Get proto from pool
		msg := messagePool.Get().(*Proto)
		if msg == nil {
			t.Fatal("Expected proto from pool, got nil")
		}

		// Modify proto
		msg.Version = 1
		msg.Operation = 100
		msg.Sequence = 1
		msg.Body = []byte("test")

		// Put back to pool
		putMessageToPool(msg)

		// Proto should be reset
		if msg.Version != 0 || msg.Operation != 0 || msg.Sequence != 0 || msg.Body != nil {
			t.Error("Proto was not properly reset when returned to pool")
		}
	})

	t.Run("PoolReuse", func(t *testing.T) {
		// Get and return proto
		msg1 := messagePool.Get().(*Proto)
		putMessageToPool(msg1)

		// Get again - should potentially reuse
		msg2 := messagePool.Get().(*Proto)
		if msg2 == nil {
			t.Fatal("Expected proto from pool, got nil")
		}

		// Clean up
		putMessageToPool(msg2)
	})
}

func TestPutMessageToPool(t *testing.T) {
	t.Run("MessageReset", func(t *testing.T) {
		msg := &Proto{
			Version:   1,
			Operation: 100,
			Sequence:  1,
			Body:      []byte("test data"),
		}

		putMessageToPool(msg)

		// Check that proto was reset
		if msg.Version != 0 {
			t.Errorf("Expected Version 0, got %d", msg.Version)
		}
		if msg.Operation != 0 {
			t.Errorf("Expected Operation 0, got %d", msg.Operation)
		}
		if msg.Sequence != 0 {
			t.Errorf("Expected Sequence 0, got %d", msg.Sequence)
		}
		if msg.Body != nil {
			t.Errorf("Expected Body nil, got %v", msg.Body)
		}
	})
}

func TestEventHandlerRegistration(t *testing.T) {
	// OnTextMessageRegistration test removed - only binary transmission supported now

	t.Run("OnBinaryMessageRegistration", func(t *testing.T) {
		bwp := New()

		bwp.OnBinaryMessage(func(ctx context.Context, session *Session, proto *Proto) error {
			return nil
		})
	})

	t.Run("OnConnectRegistration", func(t *testing.T) {
		bwp := New()

		bwp.OnConnect(func(ctx context.Context, session *Session) error {
			return nil
		})
	})

	t.Run("OnCloseRegistration", func(t *testing.T) {
		bwp := New()

		bwp.OnClose(func(ctx context.Context, session *Session, code blazewave.StatusCode, reason string) error {
			return nil
		})
	})

	t.Run("OnErrorRegistration", func(t *testing.T) {
		bwp := New()

		bwp.OnError(func(ctx context.Context, session *Session, err error) error {
			return nil
		})
	})

	t.Run("OnDisconnectRegistration", func(t *testing.T) {
		bwp := New()

		bwp.OnDisconnect(func(ctx context.Context, session *Session) error {
			return nil
		})
	})

	t.Run("OnPingRegistration", func(t *testing.T) {
		bwp := New()

		bwp.OnPing(func(ctx context.Context, session *Session, payload []byte) error {
			return nil
		})
	})

	t.Run("OnPongRegistration", func(t *testing.T) {
		bwp := New()

		bwp.OnPong(func(ctx context.Context, session *Session, payload []byte) error {
			return nil
		})
	})
}

func TestEventHandlerChaining(t *testing.T) {
	t.Run("MultipleHandlersForSameEvent", func(t *testing.T) {
		bwp := New()

		var callOrder []int
		var mu sync.Mutex

		// Register multiple handlers for the same event
		bwp.OnConnect(
			func(ctx context.Context, session *Session) error {
				mu.Lock()
				callOrder = append(callOrder, 1)
				mu.Unlock()
				return nil
			},
			func(ctx context.Context, session *Session) error {
				mu.Lock()
				callOrder = append(callOrder, 2)
				mu.Unlock()
				return nil
			},
			func(ctx context.Context, session *Session) error {
				mu.Lock()
				callOrder = append(callOrder, 3)
				mu.Unlock()
				return nil
			},
		)

		// Verify handlers were registered (we can't easily test execution without mocking blazewave)
		if bwp.server == nil {
			t.Error("Server should not be nil after registering handlers")
		}
	})

	// ErrorHandlingInChain test removed - only binary transmission supported now
}

func TestConcurrentEventHandlerRegistration(t *testing.T) {
	t.Run("ConcurrentRegistration", func(t *testing.T) {
		bwp := New()

		var wg sync.WaitGroup
		numGoroutines := 10

		wg.Add(numGoroutines)

		// Concurrently register handlers
		for i := 0; i < numGoroutines; i++ {
			go func(id int) {
				defer wg.Done()

				// OnTextMessage removed - only binary transmission supported now

				bwp.OnConnect(func(ctx context.Context, session *Session) error {
					return nil
				})
			}(i)
		}

		wg.Wait()

		// Verify server is still intact
		if bwp.server == nil {
			t.Error("Server should not be nil after concurrent handler registration")
		}
	})
}

func BenchmarkMessagePool(b *testing.B) {
	b.Run("PoolGetPut", func(b *testing.B) {
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			msg := messagePool.Get().(*Proto)
			msg.Version = 1
			msg.Operation = 100
			msg.Body = []byte("benchmark test")
			putMessageToPool(msg)
		}
	})

	b.Run("DirectAllocation", func(b *testing.B) {
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			msg := &Proto{}
			msg.Version = 1
			msg.Operation = 100
			msg.Body = []byte("benchmark test")
			msg.Reset()
		}
	})
}

func BenchmarkEventHandlerRegistration(b *testing.B) {
	// SingleHandlerRegistration benchmark removed - only binary transmission supported now

	// MultipleHandlerRegistration benchmark removed - only binary transmission supported now
}

func TestMessagePoolConcurrency(t *testing.T) {
	t.Run("ConcurrentAccess", func(t *testing.T) {
		var wg sync.WaitGroup
		numGoroutines := 100

		wg.Add(numGoroutines)

		for i := 0; i < numGoroutines; i++ {
			go func() {
				defer wg.Done()

				// Get proto from pool
				msg := messagePool.Get().(*Proto)
				if msg == nil {
					t.Error("Got nil proto from pool")
					return
				}

				// Use proto
				msg.Version = 1
				msg.Operation = 100
				msg.Body = []byte("concurrent test")

				// Short delay to simulate processing
				time.Sleep(time.Microsecond)

				// Return to pool
				putMessageToPool(msg)
			}()
		}

		wg.Wait()
	})
}
