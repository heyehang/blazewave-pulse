package blazewavepulse

import (
	"context"
	"encoding/binary"
	"time"

	"github.com/heyehang/blazewave/v2"
)

// blazewaveConnAdapter adapts blazewave.Conn to ConnInterface
type blazewaveConnAdapter struct {
	conn *blazewave.Conn
}

// WriteMessage writes the proto header and body as one WebSocket payload.
// blazewave copies the parts once into the frame buffer.
func (b *blazewaveConnAdapter) WriteMessage(ctx context.Context, messageType int, header []byte, body []byte) error {
	return b.conn.WriteParts(ctx, blazewave.MessageType(messageType), header, body)
}

// WriteFrame writes one already encoded server frame.
func (b *blazewaveConnAdapter) WriteFrame(ctx context.Context, frame []byte) error {
	return b.conn.WriteFrame(ctx, frame)
}

// WriteFrames writes several already encoded server frames in one syscall.
func (b *blazewaveConnAdapter) WriteFrames(ctx context.Context, frames [][]byte) error {
	return b.conn.WriteFrames(ctx, frames)
}

// SetWriteDeadline sets the write deadline on the underlying socket.
func (b *blazewaveConnAdapter) SetWriteDeadline(t time.Time) error {
	return b.conn.SetWriteDeadline(t)
}

func fillProtoHeader(header []byte, msg *Proto) {
	packLen := _protoRawHeaderSize + len(msg.Body)
	binary.BigEndian.PutUint32(header[_protoPackOffset:], uint32(packLen))
	binary.BigEndian.PutUint16(header[_protoHeaderOffset:], uint16(_protoRawHeaderSize))
	binary.BigEndian.PutUint16(header[_protoVerOffset:], uint16(msg.Version))
	binary.BigEndian.PutUint32(header[_protoOpOffset:], uint32(msg.Operation))
	binary.BigEndian.PutUint32(header[_protoSeqOffset:], uint32(msg.Sequence))
}

func (b *blazewaveConnAdapter) Close() error {
	return b.conn.CloseNow()
}

func (b *blazewaveConnAdapter) RemoteAddr() string {
	return b.conn.RemoteAddr().String()
}

func (b *blazewaveConnAdapter) LocalAddr() string {
	return b.conn.LocalAddr().String()
}
