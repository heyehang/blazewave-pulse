package blazewavepulse

import (
	"context"
	"testing"

	"github.com/heyehang/blazewave/v2"
)

func TestOnBinaryMessageRegisteredTwiceDecodesOnce(t *testing.T) {
	bwp := New()
	defer bwp.Stop()

	var seen []*Proto
	record := func(ctx context.Context, session *Session, proto *Proto) error {
		seen = append(seen, proto)
		return nil
	}
	bwp.OnBinaryMessage(record)
	bwp.OnBinaryMessage(record)

	session := createTestSession("session-binary", nil)
	bwp.manager.Put(session.key, session)
	conn := &blazewave.Conn{Metadata: blazewave.NewMetadata()}
	conn.Metadata.Set(sessionKey, session.key)

	if err := bwp.dispatchBinary(context.Background(), conn, createValidPayload(1, 2, 3, []byte("x"))); err != nil {
		t.Fatal(err)
	}
	if len(seen) != 2 {
		t.Fatalf("handlers called %d times, want 2", len(seen))
	}
	if seen[0] != seen[1] {
		t.Fatal("each registration decoded the payload separately")
	}
}

func TestDispatchBinaryWithoutHandlersSkipsDecode(t *testing.T) {
	bwp := New()
	defer bwp.Stop()

	session := createTestSession("session-nodecode", nil)
	bwp.manager.Put(session.key, session)
	conn := &blazewave.Conn{Metadata: blazewave.NewMetadata()}
	conn.Metadata.Set(sessionKey, session.key)

	if err := bwp.dispatchBinary(context.Background(), conn, []byte{0}); err != nil {
		t.Fatalf("payload was decoded with no handlers: %v", err)
	}
}
