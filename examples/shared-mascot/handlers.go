package main

import (
	"context"
	"encoding/json"
	"log"

	blazewavepulse "github.com/heyehang/blazewave-pulse/v2"

	"github.com/heyehang/blazewave-pulse/examples/internal"
)

// Protocol operations for shared mascot
const (
	OpUserRegister   = internal.OpUserRegister
	OpMascotMove     = internal.OpMascotMove
	OpMascotPosition = internal.OpMascotPosition
	OpUserJoined     = internal.OpUserJoined
	OpUserLeft       = internal.OpUserLeft
	OpUsersList      = internal.OpUsersList
)

// MascotPosition represents the position of the shared mascot
type MascotPosition struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// UserInfo represents user information
type UserInfo struct {
	UserID string `json:"userId"`
	Time   string `json:"time"`
}

// UserRegisterHandler handles user registration operations
type UserRegisterHandler struct {
	*internal.BaseHandler
	server *SharedMascotServer
}

// NewUserRegisterHandler creates a new user register handler
func NewUserRegisterHandler(server *SharedMascotServer) *UserRegisterHandler {
	return &UserRegisterHandler{
		BaseHandler: internal.NewBaseHandler(OpUserRegister, server.encoder),
		server:      server,
	}
}

// Handle processes user registration messages
func (h *UserRegisterHandler) Handle(ctx context.Context, session *blazewavepulse.Session, body []byte) error {
	var userInfo UserInfo
	if err := json.Unmarshal(body, &userInfo); err != nil {
		log.Printf("❌ Parse error: %v", err)
		return nil
	}

	// Register user in session manager
	h.server.sessionManager.RegisterUser(session.Key(), userInfo.UserID)
	log.Printf("👤 User %s registered", userInfo.UserID)

	// Send user list to new user
	_ = h.SendMessage(session, OpUsersList, h.server.sessionManager.GetAllUserIDs())

	// Broadcast user joined to others
	_ = h.BroadcastOthersMessage(h.server.GetPulse(), OpUserJoined, userInfo, session.Key())

	return nil
}

// MascotMoveHandler handles mascot movement operations
type MascotMoveHandler struct {
	*internal.BaseHandler
	server *SharedMascotServer
}

// NewMascotMoveHandler creates a new mascot move handler
func NewMascotMoveHandler(server *SharedMascotServer) *MascotMoveHandler {
	return &MascotMoveHandler{
		BaseHandler: internal.NewBaseHandler(OpMascotMove, server.encoder),
		server:      server,
	}
}

// Handle processes mascot movement messages
func (h *MascotMoveHandler) Handle(ctx context.Context, session *blazewavepulse.Session, body []byte) error {
	var position MascotPosition
	if err := json.Unmarshal(body, &position); err != nil {
		log.Printf("❌ Parse error: %v", err)
		return nil
	}

	// Update server position
	h.server.updatePosition(position)
	log.Printf("🎯 Mascot moved to (%.1f, %.1f)", position.X, position.Y)

	// Broadcast position to all others
	_ = h.BroadcastOthersMessage(h.server.GetPulse(), OpMascotPosition, position, session.Key())

	return nil
}
