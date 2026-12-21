package blazewavepulse

import (
	"context"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/heyehang/blazewave/v2"
)

func TestWriteStallClosesRealConn(t *testing.T) {
	config := DefaultConfig()
	config.HeartbeatInterval = 0
	config.HeartbeatTimeout = 0
	config.SessionConfig.WriteStallLimit = 40 * time.Millisecond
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

	body := make([]byte, 64*1024)
	for i := 0; i < 64; i++ {
		_ = bwp.Broadcast(ctx, &Proto{Version: 1, Operation: 1, Sequence: int32(i + 1), Body: body})
	}
	time.Sleep(80 * time.Millisecond)
	done := make(chan error, 1)
	go func() {
		done <- bwp.Broadcast(ctx, &Proto{Version: 1, Operation: 1, Sequence: 100, Body: body})
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("broadcast blocked while closing a stalled session")
	}
}
