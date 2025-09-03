package blazewavepulse

import (
	"context"
	"sync"

	"github.com/heyehang/blazewave"
)

// messagePool message object pool to avoid frequent allocation
var messagePool = sync.Pool{
	New: func() interface{} {
		return &Proto{}
	},
}

// putMessageToPool puts the proto object back to the pool
func putMessageToPool(msg *Proto) {
	msg.Reset()
	messagePool.Put(msg)
}

// Remove the implementation of onTextMessage and use binary transfers to improve performance

// OnBinaryMessage
func (bwp *BlazeWavePulse) OnBinaryMessage(handlers ...func(ctx context.Context, session *Session, proto *Proto) error) {
	bwp.server.OnBinaryMessage(func(ctx context.Context, conn *blazewave.Conn, payload []byte) error {
		key, exists := conn.Metadata.Get(sessionKey)
		if !exists {
			return nil
		}

		session, exists := bwp.manager.Get(key)
		if !exists {
			return nil
		}

		msg := messagePool.Get().(*Proto)
		defer putMessageToPool(msg)

		if err := msg.ReadBinary(payload); err != nil {
			return err
		}

		for _, handler := range handlers {
			if err := handler(ctx, session, msg); err != nil {
				return err
			}
		}

		return nil
	})
}

// OnConnect
func (bwp *BlazeWavePulse) OnConnect(handlers ...func(ctx context.Context, session *Session) error) {
	// Delay registration before the connection is bound to the session
	// because onConnect is called after the connection is bound to the session
	bwp.onConnectHandlers = append(bwp.onConnectHandlers, handlers...)
}

// OnClose
func (bwp *BlazeWavePulse) OnClose(handlers ...func(ctx context.Context, session *Session, code blazewave.StatusCode, reason string) error) {
	bwp.server.OnClose(func(ctx context.Context, conn *blazewave.Conn, code blazewave.StatusCode, reason string) error {
		key, exists := conn.Metadata.Get(sessionKey)
		if !exists {
			return nil
		}

		session, exists := bwp.manager.Get(key)
		if !exists {
			return nil
		}

		for _, handler := range handlers {
			if err := handler(ctx, session, code, reason); err != nil {
				return err
			}
		}

		bwp.manager.Delete(key)

		return nil
	})
}

// OnError
func (bwp *BlazeWavePulse) OnError(handlers ...func(ctx context.Context, session *Session, err error) error) {
	bwp.server.OnError(func(ctx context.Context, conn *blazewave.Conn, err error) error {
		key, exists := conn.Metadata.Get(sessionKey)
		if !exists {
			return nil
		}

		session, exists := bwp.manager.Get(key)
		if !exists {
			return nil
		}

		for _, handler := range handlers {
			if err := handler(ctx, session, err); err != nil {
				return err
			}
		}

		return nil
	})
}

// OnDisconnect
func (bwp *BlazeWavePulse) OnDisconnect(handlers ...func(ctx context.Context, session *Session) error) {
	bwp.server.OnDisconnect(func(ctx context.Context, conn *blazewave.Conn) error {
		key, exists := conn.Metadata.Get(sessionKey)
		if !exists {
			return nil
		}

		session, exists := bwp.manager.Get(key)
		if !exists {
			return nil
		}

		for _, handler := range handlers {
			if err := handler(ctx, session); err != nil {
				return err
			}
		}

		return nil
	})
}

// OnPing
func (bwp *BlazeWavePulse) OnPing(handlers ...func(ctx context.Context, session *Session, payload []byte) error) {
	bwp.server.OnPing(func(ctx context.Context, conn *blazewave.Conn, payload []byte) error {
		key, exists := conn.Metadata.Get(sessionKey)
		if !exists {
			return nil
		}

		session, exists := bwp.manager.Get(key)
		if !exists {
			return nil
		}

		for _, handler := range handlers {
			if err := handler(ctx, session, payload); err != nil {
				return err
			}
		}

		return nil
	})
}

// OnPong
func (bwp *BlazeWavePulse) OnPong(handlers ...func(ctx context.Context, session *Session, payload []byte) error) {
	bwp.server.OnPong(func(ctx context.Context, conn *blazewave.Conn, payload []byte) error {
		key, exists := conn.Metadata.Get(sessionKey)
		if !exists {
			return nil
		}

		session, exists := bwp.manager.Get(key)
		if !exists {
			return nil
		}

		for _, handler := range handlers {
			if err := handler(ctx, session, payload); err != nil {
				return err
			}
		}

		return nil
	})
}
