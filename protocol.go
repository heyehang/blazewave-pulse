package blazewavepulse

import (
	"context"
	"encoding/binary"
)

// Proto represents a message in the BlazeWavePulse protocol
type Proto struct {
	Version   int32  `json:"ver"`
	Operation int32  `json:"op"`
	Sequence  int32  `json:"seq"`
	Body      []byte `json:"body"`
}

// ReadBinary read a message from payload bytes
func (m *Proto) ReadBinary(payload []byte) (err error) {
	var (
		bodyLen   int
		headerLen int16
		packLen   int32
	)

	if len(payload) < _protoRawHeaderSize {
		return ErrProtoPackLen
	}

	packLen = int32(binary.BigEndian.Uint32(payload[_protoPackOffset:_protoHeaderOffset]))
	headerLen = int16(binary.BigEndian.Uint16(payload[_protoHeaderOffset:_protoVerOffset]))
	m.Version = int32(binary.BigEndian.Uint16(payload[_protoVerOffset:_protoOpOffset]))
	m.Operation = int32(binary.BigEndian.Uint32(payload[_protoOpOffset:_protoSeqOffset]))
	m.Sequence = int32(binary.BigEndian.Uint32(payload[_protoSeqOffset:]))

	if packLen < 0 || packLen > _protoMaxPackSize {
		return ErrProtoPackLen
	}

	if headerLen != _protoRawHeaderSize {
		return ErrProtoHeaderLen
	}

	if packLen < int32(headerLen) || int(packLen) > len(payload) {
		return ErrProtoPackLen
	}

	if bodyLen = int(packLen - int32(headerLen)); bodyLen > 0 {
		m.Body = payload[headerLen:packLen]
	} else {
		m.Body = nil
	}

	return
}

// WriteConn write a message to blazewave connection
func (m *Proto) WriteConn(ctx context.Context, conn ConnInterface) (err error) {
	if m == nil {
		return ErrMessageNil
	}

	return m.writeBinary(ctx, conn)
}

// writeBinary write a message to conn interface
func (m *Proto) writeBinary(ctx context.Context, conn ConnInterface) (err error) {
	if m == nil {
		return ErrMessageNil
	}

	if conn == nil {
		return ErrConnNil
	}

	frame := encodeBroadcastFrame(m.Version, m.Operation, m.Sequence, m.Body)
	err = conn.WriteFrame(ctx, frame.bytes())
	releaseRef(frame.buf)
	return err
}

// Reset resets the message
func (m *Proto) Reset() {
	m.Body = nil
	m.Operation = 0
	m.Sequence = 0
	m.Version = 0
}

// Init initializes the message with a private copy of body.
// Callers may reuse or overwrite body as soon as Init returns.
func (m *Proto) Init(version, operation, sequence int32, body []byte) {
	m.Version = version
	m.Operation = operation
	m.Sequence = sequence
	if body == nil {
		m.Body = nil
		return
	}
	if len(body) == 0 {
		m.Body = []byte{}
		return
	}
	copied := make([]byte, len(body))
	copy(copied, body)
	m.Body = copied
}
