package blazewavepulse

import (
	"context"
	"encoding/binary"
	"sync"
)

// Proto represents a message in the BlazeWavePulse protocol
type Proto struct {
	Version   int32  `json:"ver"`
	Operation int32  `json:"op"`
	Sequence  int32  `json:"seq"`
	Body      []byte `json:"body"`
}

// headerBufferPool pools header buffers to reduce allocations
var headerBufferPool = sync.Pool{
	New: func() interface{} {
		buf := make([]byte, _protoRawHeaderSize)
		return &buf
	},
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

	if bodyLen = int(packLen - int32(headerLen)); bodyLen > 0 {
		m.Body = payload[headerLen:packLen]
	} else {
		m.Body = nil
	}

	return
}

// writeBinaryConn write a message to blazewave connection
func (m *Proto) WriteConn(ctx context.Context, conn ConnInterface) (err error) {
	if m == nil {
		return ErrMessageNil
	}

	return m.writeBinary(ctx, conn)
}

// WriteBinary write a message to conn interface
func (m *Proto) writeBinary(ctx context.Context, conn ConnInterface) (err error) {
	if m == nil {
		return ErrMessageNil
	}

	if conn == nil {
		return ErrConnNil
	}

	header := *headerBufferPool.Get().(*[]byte)
	defer headerBufferPool.Put(&header)

	packLen := _protoRawHeaderSize + len(m.Body)

	binary.BigEndian.PutUint32(header[_protoPackOffset:], uint32(packLen))
	binary.BigEndian.PutUint16(header[_protoHeaderOffset:], uint16(_protoRawHeaderSize))
	binary.BigEndian.PutUint16(header[_protoVerOffset:], uint16(m.Version))
	binary.BigEndian.PutUint32(header[_protoOpOffset:], uint32(m.Operation))
	binary.BigEndian.PutUint32(header[_protoSeqOffset:], uint32(m.Sequence))

	return conn.WriteMessage(ctx, MessageBinary, header, m.Body)
}

// Reset resets the message
func (m *Proto) Reset() {
	m.Body = nil
	m.Operation = 0
	m.Sequence = 0
	m.Version = 0
}

// Init initializes the message with raw data
func (m *Proto) Init(version, operation, sequence int32, body []byte) {
	m.Version = version
	m.Operation = operation
	m.Sequence = sequence
	m.Body = body
}
