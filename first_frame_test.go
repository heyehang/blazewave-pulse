package blazewavepulse

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/heyehang/blazewave/v2"
)

// rawUpgrade sends the upgrade request and the given client frames in one
// write, so the frames are already buffered when the server's read loop starts.
func rawUpgrade(t *testing.T, addr string, frames ...[]byte) net.Conn {
	t.Helper()
	nc, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	buf := []byte("GET / HTTP/1.1\r\nHost: example.com\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n" +
		"Sec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\nSec-WebSocket-Version: 13\r\n\r\n")
	for _, f := range frames {
		buf = append(buf, f...)
	}
	if _, err := nc.Write(buf); err != nil {
		t.Fatal(err)
	}
	return nc
}

// maskedFrame builds a client frame with a payload under 126 bytes.
func maskedFrame(opcode byte, payload []byte) []byte {
	mask := [4]byte{9, 8, 7, 6}
	f := []byte{0x80 | opcode, 0x80 | byte(len(payload)), mask[0], mask[1], mask[2], mask[3]}
	for i, b := range payload {
		f = append(f, b^mask[i%4])
	}
	return f
}

func startHandleRequest(t *testing.T, bwp *BlazeWavePulse) (*httptest.Server, <-chan struct{}) {
	t.Helper()
	handled := make(chan struct{}, 64)
	// blazewave runs connect handlers inside Accept; stalling there holds
	// Accept open long enough for a read loop started early to dispatch.
	bwp.server.OnConnect(func(ctx context.Context, conn *blazewave.Conn) error {
		time.Sleep(30 * time.Millisecond)
		return nil
	})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = bwp.HandleRequest(w, r)
		handled <- struct{}{}
	}))
	t.Cleanup(srv.Close)
	return srv, handled
}

func TestFirstFrameReachesSessionHandler(t *testing.T) {
	bwp := NewBlazeWavePulse(DefaultConfig())
	defer bwp.Stop()
	got := make(chan int32, 4)
	bwp.OnBinaryMessage(func(ctx context.Context, session *Session, proto *Proto) error {
		got <- proto.Sequence
		return nil
	})
	srv, _ := startHandleRequest(t, bwp)

	for i := int32(1); i <= 5; i++ {
		nc := rawUpgrade(t, srv.Listener.Addr().String(), maskedFrame(0x2, createValidPayload(1, 1, i, []byte("x"))))
		select {
		case seq := <-got:
			if seq != i {
				t.Fatalf("conn %d: got sequence %d", i, seq)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("conn %d: first frame sent with the upgrade was dropped", i)
		}
		nc.Close()
	}
}

func TestImmediateDisconnectLeavesNoSession(t *testing.T) {
	bwp := NewBlazeWavePulse(DefaultConfig())
	defer bwp.Stop()
	srv, handled := startHandleRequest(t, bwp)

	closeFrame := maskedFrame(0x8, []byte{0x03, 0xe8})
	const conns = 5
	for i := 0; i < conns; i++ {
		nc := rawUpgrade(t, srv.Listener.Addr().String(), closeFrame)
		nc.Close()
	}
	for i := 0; i < conns; i++ {
		select {
		case <-handled:
		case <-time.After(3 * time.Second):
			t.Fatalf("only %d/%d HandleRequest calls returned", i, conns)
		}
	}
	deadline := time.Now().Add(3 * time.Second)
	for bwp.GetSessionCount() != 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if n := bwp.GetSessionCount(); n != 0 {
		t.Fatalf("%d sessions left after their connections closed during the handshake", n)
	}
}
