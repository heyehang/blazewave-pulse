package blazewavepulse

import (
	"context"
	"net/http"
	"sync"
	"testing"
	"time"
)

type batchMockConn struct {
	mockConnInterface
	mu      sync.Mutex
	batches [][][]byte
}

func (m *batchMockConn) WriteFrames(ctx context.Context, frames [][]byte) error {
	copied := make([][]byte, len(frames))
	copy(copied, frames)
	m.mu.Lock()
	m.batches = append(m.batches, copied)
	m.mu.Unlock()
	for _, frame := range frames {
		if err := m.WriteFrame(ctx, frame); err != nil {
			return err
		}
	}
	return nil
}

func TestWriteLoopCoalescesQueuedMessages(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	conn := &batchMockConn{mockConnInterface: *newMockConn()}
	conn.writeFunc = func(ctx context.Context, messageType int, data []byte) error {
		select {
		case <-started:
		default:
			close(started)
			<-release
		}
		return nil
	}
	req, _ := http.NewRequest(http.MethodGet, "/ws", nil)
	config := DefaultConfig().SessionConfig
	session := newSessionWithConfig(conn, req, nil, nil, config, nil, nil)
	defer func() {
		session.Close()
		session.waitExit()
	}()

	if err := session.SendBinary(context.Background(), 1, 1, 1, []byte("payload")); err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("first write did not start")
	}
	for i := 1; i < 4; i++ {
		if err := session.SendBinary(context.Background(), 1, 1, int32(i+1), []byte("payload")); err != nil {
			t.Fatal(err)
		}
	}
	close(release)

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		conn.mu.Lock()
		n := 0
		maxBatch := 0
		for _, batch := range conn.batches {
			n += len(batch)
			if len(batch) > maxBatch {
				maxBatch = len(batch)
			}
		}
		conn.mu.Unlock()
		if n >= 3 && maxBatch >= 3 {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("queued messages were not written as one batch")
}
