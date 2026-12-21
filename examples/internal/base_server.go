package internal

import (
	"context"
	"log"
	"net/http"

	blazewavepulse "github.com/heyehang/blazewave-pulse/v2"

	"github.com/heyehang/blazewave/v2"
)

// BaseServer provides common functionality for WebSocket servers using Template Method pattern
type BaseServer struct {
	pulse           *blazewavepulse.BlazeWavePulse
	messageRegistry *MessageHandlerRegistry
	encoder         ProtocolEncoder
}

// NewBaseServer creates a new base server with common functionality
func NewBaseServer(encoder ProtocolEncoder) *BaseServer {
	return &BaseServer{
		pulse:           blazewavepulse.New(),
		messageRegistry: NewMessageHandlerRegistry(encoder),
		encoder:         encoder,
	}
}

// GetPulse returns the underlying BlazeWavePulse instance
func (s *BaseServer) GetPulse() *blazewavepulse.BlazeWavePulse {
	return s.pulse
}

// GetMessageRegistry returns the message handler registry
func (s *BaseServer) GetMessageRegistry() *MessageHandlerRegistry {
	return s.messageRegistry
}

// SetupCommonHandlers sets up common event handlers (Template Method)
func (s *BaseServer) SetupCommonHandlers() {
	s.pulse.OnConnect(func(ctx context.Context, session *blazewavepulse.Session) error {
		log.Printf("✅ New connection: %s", session.Key())
		return s.OnConnect(ctx, session)
	})

	s.pulse.OnDisconnect(func(ctx context.Context, session *blazewavepulse.Session) error {
		log.Printf("❌ Disconnected: %s", session.Key())
		return s.OnDisconnect(ctx, session)
	})

	s.pulse.OnBinaryMessage(func(ctx context.Context, session *blazewavepulse.Session, proto *blazewavepulse.Proto) error {
		log.Printf("📥 Proto: op=%d, body=%s", proto.Operation, string(proto.Body))
		return s.messageRegistry.HandleMessage(ctx, session, proto.Operation, proto.Body)
	})

	s.pulse.OnClose(func(ctx context.Context, session *blazewavepulse.Session, code blazewave.StatusCode, reason string) error {
		log.Printf("🔒 Connection closed: %s", session.Key())
		s.pulse.CloseSession(session.Key())
		return s.OnClose(ctx, session, code, reason)
	})
}

// OnConnect is called when a new connection is established (to be overridden by subclasses)
func (s *BaseServer) OnConnect(ctx context.Context, session *blazewavepulse.Session) error {
	return nil
}

// OnDisconnect is called when a connection is disconnected (to be overridden by subclasses)
func (s *BaseServer) OnDisconnect(ctx context.Context, session *blazewavepulse.Session) error {
	return nil
}

// OnClose is called when a connection is closed (to be overridden by subclasses)
func (s *BaseServer) OnClose(ctx context.Context, session *blazewavepulse.Session, code blazewave.StatusCode, reason string) error {
	return nil
}

// ServeHTTP implements http.Handler interface
func (s *BaseServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	_ = s.pulse.HandleRequest(w, r)
}

// CloseAllSessions closes all active sessions
func (s *BaseServer) CloseAllSessions() {
	s.pulse.CloseAllSessions()
}

// GetSessionCount returns the number of active sessions
func (s *BaseServer) GetSessionCount() int {
	return s.pulse.GetSessionCount()
}
