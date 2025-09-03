package blazewavepulse

import (
	"context"

	"github.com/heyehang/blazewave"
)

// blazewaveConnAdapter adapts blazewave.Conn to ConnInterface
type blazewaveConnAdapter struct {
	conn *blazewave.Conn
}

// WriteMessage implements true zero-copy writing using blazewave's Writer interface
// The blazewave.Conn supports true zero-copy writing using its Writer interface
func (b *blazewaveConnAdapter) WriteMessage(ctx context.Context, messageType int, header []byte, body []byte) error {
	writer, err := b.conn.Writer(ctx, blazewave.MessageType(messageType))
	if err != nil {
		return err
	}
	defer writer.Close()

	if len(header) > 0 {
		_, err = writer.Write(header)
		if err != nil {
			return err
		}
	}

	if len(body) > 0 {
		_, err = writer.Write(body)
		if err != nil {
			return err
		}
	}

	return writer.Close()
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
