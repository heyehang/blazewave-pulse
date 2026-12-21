package blazewavepulse

import (
	"context"
	"encoding/binary"
	"errors"
	"testing"
)

func protoHeader(packLen uint32, headerLen uint16) []byte {
	b := make([]byte, _protoRawHeaderSize)
	binary.BigEndian.PutUint32(b[_protoPackOffset:], packLen)
	binary.BigEndian.PutUint16(b[_protoHeaderOffset:], headerLen)
	return b
}

func TestReadBinaryRejectsBadPackLen(t *testing.T) {
	for _, tc := range []struct {
		name    string
		payload []byte
	}{
		{"beyond payload", protoHeader(100, _protoRawHeaderSize)},
		{"one past payload", append(protoHeader(_protoRawHeaderSize+4, _protoRawHeaderSize), 1, 2, 3)},
		{"below header", protoHeader(10, _protoRawHeaderSize)},
		{"zero", protoHeader(0, _protoRawHeaderSize)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var p Proto
			if err := p.ReadBinary(tc.payload); !errors.Is(err, ErrProtoPackLen) {
				t.Fatalf("err = %v, want ErrProtoPackLen", err)
			}
		})
	}
}

func TestReadBinaryIgnoresTrailingBytes(t *testing.T) {
	payload := append(protoHeader(_protoRawHeaderSize+2, _protoRawHeaderSize), 'h', 'i', 'x', 'y')
	var p Proto
	if err := p.ReadBinary(payload); err != nil {
		t.Fatal(err)
	}
	if string(p.Body) != "hi" {
		t.Fatalf("body = %q, want %q", p.Body, "hi")
	}
}

func TestValidateFillsNilSections(t *testing.T) {
	for _, c := range []*Config{
		{},
		{SessionConfig: &SessionConfig{}},
	} {
		if err := c.Validate(); err != nil {
			t.Fatal(err)
		}
		if c.SessionConfig == nil || c.SessionConfig.RingConfig == nil {
			t.Fatal("nil section left after Validate")
		}
		if c.SessionConfig.RingConfig.MaxRingSize != 1024 || c.SessionConfig.WriteStallLimit <= 0 {
			t.Fatalf("defaults not applied: %+v %+v", c.SessionConfig, c.SessionConfig.RingConfig)
		}
	}
	NewBlazeWavePulse(&Config{}).Stop()
}

func TestNilProtoReturnsErrMessageNil(t *testing.T) {
	bwp := New()
	defer bwp.Stop()
	ctx := context.Background()
	for name, err := range map[string]error{
		"Broadcast":              bwp.Broadcast(ctx, nil),
		"BroadcastOthers":        bwp.BroadcastOthers(ctx, nil, "k"),
		"BroadcastToSessionKeys": bwp.BroadcastToSessionKeys(ctx, nil, []string{"k"}),
		"BroadcastToSessionTags": bwp.BroadcastToSessionTags(ctx, nil, "t"),
		"SendToSessionKey":       bwp.SendToSessionKey(ctx, "k", nil),
	} {
		if !errors.Is(err, ErrMessageNil) {
			t.Errorf("%s: err = %v, want ErrMessageNil", name, err)
		}
	}
}
