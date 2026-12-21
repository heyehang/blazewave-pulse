package blazewavepulse

import (
	"context"
	"slices"
	"sync"

	"github.com/heyehang/blazewave/v2"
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

type (
	sessionHandler = func(ctx context.Context, session *Session) error
	protoHandler   = func(ctx context.Context, session *Session, proto *Proto) error
	errorHandler   = func(ctx context.Context, session *Session, err error) error
	closeHandler   = func(ctx context.Context, session *Session, code blazewave.StatusCode, reason string) error
	payloadHandler = func(ctx context.Context, session *Session, payload []byte) error
)

// pulseHandlers must not be mutated after it is published.
type pulseHandlers struct {
	connect    []sessionHandler
	disconnect []sessionHandler
	close      []closeHandler
	binary     []protoHandler
	errs       []errorHandler
	ping       []payloadHandler
	pong       []payloadHandler
}

var emptyPulseHandlers = &pulseHandlers{}

func (bwp *BlazeWavePulse) handlerSet() *pulseHandlers {
	if h := bwp.handlers.Load(); h != nil {
		return h
	}
	return emptyPulseHandlers
}

// updateHandlers publishes a modified copy, so dispatch never takes a lock.
func (bwp *BlazeWavePulse) updateHandlers(mutate func(h *pulseHandlers)) {
	bwp.handlerMu.Lock()
	defer bwp.handlerMu.Unlock()
	cur := bwp.handlerSet()
	next := &pulseHandlers{
		connect:    slices.Clip(cur.connect),
		disconnect: slices.Clip(cur.disconnect),
		close:      slices.Clip(cur.close),
		binary:     slices.Clip(cur.binary),
		errs:       slices.Clip(cur.errs),
		ping:       slices.Clip(cur.ping),
		pong:       slices.Clip(cur.pong),
	}
	mutate(next)
	bwp.handlers.Store(next)
}

// bindServerEvents attaches pulse dispatch to the server exactly once. User
// handlers registered later are picked up through the handler snapshot.
func (bwp *BlazeWavePulse) bindServerEvents() {
	bwp.server.OnBinaryMessage(bwp.dispatchBinary)
	bwp.server.OnError(bwp.dispatchError)
	bwp.server.OnPing(bwp.dispatchPing)
	bwp.server.OnPong(bwp.dispatchPong)
	bwp.server.OnClose(bwp.dispatchClose)
	bwp.server.OnDisconnect(bwp.dispatchDisconnect)
}

// Remove the implementation of onTextMessage and use binary transfers to improve performance

// OnBinaryMessage
func (bwp *BlazeWavePulse) OnBinaryMessage(handlers ...func(ctx context.Context, session *Session, proto *Proto) error) {
	bwp.updateHandlers(func(h *pulseHandlers) { h.binary = append(h.binary, handlers...) })
}

// OnConnect registers handlers invoked after the session is bound to the connection.
func (bwp *BlazeWavePulse) OnConnect(handlers ...func(ctx context.Context, session *Session) error) {
	bwp.updateHandlers(func(h *pulseHandlers) { h.connect = append(h.connect, handlers...) })
}

// OnClose registers handlers invoked before the session is removed.
func (bwp *BlazeWavePulse) OnClose(handlers ...func(ctx context.Context, session *Session, code blazewave.StatusCode, reason string) error) {
	bwp.updateHandlers(func(h *pulseHandlers) { h.close = append(h.close, handlers...) })
}

// OnDisconnect registers handlers invoked before the session is removed.
func (bwp *BlazeWavePulse) OnDisconnect(handlers ...func(ctx context.Context, session *Session) error) {
	bwp.updateHandlers(func(h *pulseHandlers) { h.disconnect = append(h.disconnect, handlers...) })
}

// OnError
func (bwp *BlazeWavePulse) OnError(handlers ...func(ctx context.Context, session *Session, err error) error) {
	bwp.updateHandlers(func(h *pulseHandlers) { h.errs = append(h.errs, handlers...) })
}

// OnPing
func (bwp *BlazeWavePulse) OnPing(handlers ...func(ctx context.Context, session *Session, payload []byte) error) {
	bwp.updateHandlers(func(h *pulseHandlers) { h.ping = append(h.ping, handlers...) })
}

// OnPong
func (bwp *BlazeWavePulse) OnPong(handlers ...func(ctx context.Context, session *Session, payload []byte) error) {
	bwp.updateHandlers(func(h *pulseHandlers) { h.pong = append(h.pong, handlers...) })
}

func (bwp *BlazeWavePulse) dispatchBinary(ctx context.Context, conn *blazewave.Conn, payload []byte) error {
	handlers := bwp.handlerSet().binary
	if len(handlers) == 0 {
		return nil
	}
	session, ok := bwp.sessionFromConn(conn)
	if !ok {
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
}

func (bwp *BlazeWavePulse) dispatchConnect(ctx context.Context, session *Session) error {
	for _, handler := range bwp.handlerSet().connect {
		if err := handler(ctx, session); err != nil {
			return err
		}
	}
	return nil
}

func (bwp *BlazeWavePulse) dispatchError(ctx context.Context, conn *blazewave.Conn, err error) error {
	handlers := bwp.handlerSet().errs
	if len(handlers) == 0 {
		return nil
	}
	session, ok := bwp.sessionFromConn(conn)
	if !ok {
		return nil
	}
	for _, handler := range handlers {
		if err := handler(ctx, session, err); err != nil {
			return err
		}
	}
	return nil
}

func (bwp *BlazeWavePulse) dispatchPing(ctx context.Context, conn *blazewave.Conn, payload []byte) error {
	return bwp.dispatchPayload(ctx, bwp.handlerSet().ping, conn, payload)
}

func (bwp *BlazeWavePulse) dispatchPong(ctx context.Context, conn *blazewave.Conn, payload []byte) error {
	return bwp.dispatchPayload(ctx, bwp.handlerSet().pong, conn, payload)
}

func (bwp *BlazeWavePulse) dispatchPayload(ctx context.Context, handlers []payloadHandler, conn *blazewave.Conn, payload []byte) error {
	if len(handlers) == 0 {
		return nil
	}
	session, ok := bwp.sessionFromConn(conn)
	if !ok {
		return nil
	}
	for _, handler := range handlers {
		if err := handler(ctx, session, payload); err != nil {
			return err
		}
	}
	return nil
}

func (bwp *BlazeWavePulse) dispatchClose(ctx context.Context, conn *blazewave.Conn, code blazewave.StatusCode, reason string) error {
	session, ok := bwp.sessionFromConn(conn)
	if !ok {
		return nil
	}

	var err error
	for _, handler := range bwp.handlerSet().close {
		if err = handler(ctx, session, code, reason); err != nil {
			break
		}
	}
	bwp.removeSession(session)
	return err
}

func (bwp *BlazeWavePulse) dispatchDisconnect(ctx context.Context, conn *blazewave.Conn) error {
	session, ok := bwp.sessionFromConn(conn)
	if !ok {
		return nil
	}

	var err error
	for _, handler := range bwp.handlerSet().disconnect {
		if err = handler(ctx, session); err != nil {
			break
		}
	}
	bwp.removeSession(session)
	return err
}

func (bwp *BlazeWavePulse) sessionFromConn(conn *blazewave.Conn) (*Session, bool) {
	if conn == nil || conn.Metadata == nil {
		return nil, false
	}
	key, ok := conn.Metadata.Get(sessionKey)
	if !ok {
		return nil, false
	}
	return bwp.manager.Get(key)
}

func (bwp *BlazeWavePulse) removeSession(session *Session) {
	if session == nil {
		return
	}
	bwp.manager.Delete(session.key)
	session.release()
}
