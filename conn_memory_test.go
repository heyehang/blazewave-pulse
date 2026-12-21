package blazewavepulse

import (
	"bytes"
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/heyehang/blazewave/v2"
)

func dialPulse(t *testing.T, bwp *BlazeWavePulse) *blazewave.Conn {
	t.Helper()
	addr, _ := startPulseServer(t, bwp)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, _, err := blazewave.Dial(ctx, "ws://"+addr+"/", nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.CloseNow() })
	waitPulseSessions(t, bwp, 1)
	return conn
}

func TestFrameLargerThanReadBuffer(t *testing.T) {
	config := DefaultConfig()
	config.HeartbeatInterval = 0
	config.ReadBufferSize = 64
	bwp := NewBlazeWavePulse(config)
	got := make(chan []byte, 1)
	bwp.OnBinaryMessage(func(ctx context.Context, session *Session, proto *Proto) error {
		got <- append([]byte(nil), proto.Body...)
		return nil
	})
	conn := dialPulse(t, bwp)

	body := bytes.Repeat([]byte("0123456789abcdef"), int(MaxBodySize)/16)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := conn.Write(ctx, blazewave.MessageBinary, createValidPayload(1, 2, 3, body)); err != nil {
		t.Fatal(err)
	}
	select {
	case b := <-got:
		if !bytes.Equal(b, body) {
			t.Fatalf("body len %d, want %d", len(b), len(body))
		}
	case <-ctx.Done():
		t.Fatal("message not received")
	}
}

func TestDiscardRequest(t *testing.T) {
	for _, discard := range []bool{false, true} {
		config := DefaultConfig()
		config.HeartbeatInterval = 0
		config.DiscardRequest = discard
		bwp := NewBlazeWavePulse(config)
		dialPulse(t, bwp)

		var req *http.Request
		for _, key := range bwp.GetAllKeys() {
			if s, ok := bwp.GetSession(key); ok {
				req = s.Request()
			}
		}
		if discard && req != nil {
			t.Fatal("DiscardRequest kept the request")
		}
		if !discard && req == nil {
			t.Fatal("request not kept by default")
		}
	}
}

func TestReadBufferSizeDefault(t *testing.T) {
	config := &Config{SessionConfig: DefaultConfig().SessionConfig}
	if err := config.Validate(); err != nil {
		t.Fatal(err)
	}
	if config.ReadBufferSize != DefaultReadBufferSize {
		t.Fatalf("ReadBufferSize = %d", config.ReadBufferSize)
	}
}
