package blazewavepulse

import (
	"context"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/heyehang/blazewave/v2"
)

func TestCompressedWriteFrameSingleAndBatch(t *testing.T) {
	config := DefaultConfig()
	config.HeartbeatInterval = 0
	config.HeartbeatTimeout = 0
	server := blazewave.NewServer(
		blazewave.WithServerHeartbeatInterval(0),
		blazewave.WithServerHeartbeatTimeout(0),
		blazewave.WithServerCompressionMode(blazewave.CompressionContextTakeover),
		blazewave.WithServerCompressionThreshold(1),
	)
	bwp := NewBlazeWavePulse(config, WithBlazeWavePulseServer(server))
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
	conn, _, err := blazewave.Dial(ctx, "ws://"+ln.Addr().String()+"/", &blazewave.DialOptions{
		CommonOptions: blazewave.CommonOptions{
			CompressionMode:      blazewave.CompressionContextTakeover,
			CompressionThreshold: 1,
		},
	})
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
	if err := session.SendBinary(ctx, 1, 1, 1, []byte("one-frame")); err != nil {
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
	if msg.Sequence != 1 || string(msg.Body) != "one-frame" {
		t.Fatalf("single = %+v", msg)
	}

	if err := bwp.Broadcast(ctx, &Proto{Version: 1, Operation: 1, Sequence: 2, Body: []byte("batch-a")}); err != nil {
		t.Fatal(err)
	}
	if err := bwp.Broadcast(ctx, &Proto{Version: 1, Operation: 1, Sequence: 3, Body: []byte("batch-b")}); err != nil {
		t.Fatal(err)
	}
	for _, seq := range []int32{2, 3} {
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
