package main

import (
	"context"
	"log"
	"net/http"
	"sync"

	blazewavepulse "github.com/heyehang/blazewave-pulse/v2"

	"github.com/heyehang/blazewave-pulse/examples/internal"
	"github.com/heyehang/blazewave/v2"
)

// SharedMascotServer manages the shared mascot application using the optimized base server
type SharedMascotServer struct {
	*internal.BaseServer
	encoder        internal.ProtocolEncoder
	sessionManager *internal.SessionManager
	position       MascotPosition
	mu             sync.RWMutex
}

// NewSharedMascotServer creates and configures a new shared mascot server
func NewSharedMascotServer() *SharedMascotServer {
	encoder := &internal.JSONProtocolEncoder{}
	sessionManager := internal.NewSessionManager()

	server := &SharedMascotServer{
		BaseServer:     internal.NewBaseServer(encoder),
		encoder:        encoder,
		sessionManager: sessionManager,
		position:       MascotPosition{X: 100, Y: 100},
	}

	// Add session manager as observer
	sessionManager.AddObserver(server)

	server.setupHandlers()
	server.SetupCommonHandlers()
	return server
}

// setupHandlers configures message handlers using Command pattern
func (s *SharedMascotServer) setupHandlers() {
	registry := s.GetMessageRegistry()

	// Register handlers
	registry.RegisterHandler(NewUserRegisterHandler(s))
	registry.RegisterHandler(NewMascotMoveHandler(s))
}

// OnConnect is called when a new connection is established
func (s *SharedMascotServer) OnConnect(ctx context.Context, session *blazewavepulse.Session) error {
	log.Printf("🔗 New connection: %s", session.Key())

	// Send current mascot position to new user
	s.mu.RLock()
	position := s.position
	s.mu.RUnlock()

	baseHandler := internal.NewBaseHandler(OpMascotPosition, s.encoder)
	return baseHandler.SendMessage(session, OpMascotPosition, position)
}

// OnDisconnect is called when a connection is disconnected
func (s *SharedMascotServer) OnDisconnect(ctx context.Context, session *blazewavepulse.Session) error {
	s.sessionManager.UnregisterUser(session.Key())
	return nil
}

// OnClose is called when a connection is closed
func (s *SharedMascotServer) OnClose(ctx context.Context, session *blazewavepulse.Session, code blazewave.StatusCode, reason string) error {
	s.sessionManager.UnregisterUser(session.Key())
	return nil
}

// updatePosition updates the mascot position (thread-safe)
func (s *SharedMascotServer) updatePosition(position MascotPosition) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.position = position
}

// OnUserJoined implements SessionObserver interface
func (s *SharedMascotServer) OnUserJoined(userID string, sessionKey string) {
	log.Printf("👤 User %s joined", userID)
}

// OnUserLeft implements SessionObserver interface
func (s *SharedMascotServer) OnUserLeft(userID string, sessionKey string) {
	log.Printf("🚪 User %s left", userID)
}

// OnUserListChanged implements SessionObserver interface
func (s *SharedMascotServer) OnUserListChanged(users []string) {
	// Broadcast updated user list to all clients
	baseHandler := internal.NewBaseHandler(OpUsersList, s.encoder)
	_ = baseHandler.BroadcastMessage(s.GetPulse(), OpUsersList, users)
}

func main() {
	server := NewSharedMascotServer()

	// Serve static files
	http.Handle("/", http.FileServer(http.Dir("./shared-mascot/static")))
	http.Handle("/ws", server)

	log.Println("🦫 Shared Mascot server running at http://localhost:8881")
	log.Fatal(http.ListenAndServe(":8881", nil))
}
