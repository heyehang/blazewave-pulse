package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"

	blazewavepulse "github.com/heyehang/blazewave-pulse/v2"

	"github.com/heyehang/blazewave-pulse/examples/internal"
)

// Protocol operations for chat
const (
	OpUserJoin      = internal.OpUserJoin
	OpUserMessage   = internal.OpUserMessage
	OpSystemMessage = internal.OpSystemMessage
	OpUserLeave     = internal.OpUserLeave
	OpError         = internal.OpError
)

// ChatMessage represents a chat message
type ChatMessage struct {
	Content string `json:"content"`
	User    string `json:"user,omitempty"`
	Time    string `json:"time"`
}

// UserJoinHandler handles user join operations
type UserJoinHandler struct {
	*internal.BaseHandler
	server *ChatServer
}

// NewUserJoinHandler creates a new user join handler
func NewUserJoinHandler(server *ChatServer) *UserJoinHandler {
	return &UserJoinHandler{
		BaseHandler: internal.NewBaseHandler(OpUserJoin, server.encoder),
		server:      server,
	}
}

// Handle processes user join messages
func (h *UserJoinHandler) Handle(ctx context.Context, session *blazewavepulse.Session, body []byte) error {
	username := string(body)

	// Send welcome message to the user
	welcomeMsg := ChatMessage{
		Content: fmt.Sprintf("Welcome %s! You have joined the chat.", username),
		Time:    internal.TimeNow(),
	}
	_ = h.SendMessage(session, OpSystemMessage, welcomeMsg)

	// Broadcast join message to others
	joinMsg := ChatMessage{
		Content: fmt.Sprintf("%s joined the chat", username),
		Time:    internal.TimeNow(),
	}
	_ = h.BroadcastOthersMessage(h.server.GetPulse(), OpUserJoin, joinMsg, session.Key())

	return nil
}

// UserMessageHandler handles user message operations
type UserMessageHandler struct {
	*internal.BaseHandler
	server *ChatServer
}

// NewUserMessageHandler creates a new user message handler
func NewUserMessageHandler(server *ChatServer) *UserMessageHandler {
	return &UserMessageHandler{
		BaseHandler: internal.NewBaseHandler(OpUserMessage, server.encoder),
		server:      server,
	}
}

// Handle processes user messages
func (h *UserMessageHandler) Handle(ctx context.Context, session *blazewavepulse.Session, body []byte) error {
	var msg ChatMessage
	if err := json.Unmarshal(body, &msg); err != nil {
		log.Printf("❌ Parse error: %v", err)
		return h.SendMessage(session, OpError, ChatMessage{
			Content: "Invalid message format",
			Time:    internal.TimeNow(),
		})
	}

	// Broadcast message to all users
	broadcastMsg := ChatMessage{
		Content: msg.Content,
		User:    msg.User,
		Time:    internal.TimeNow(),
	}
	_ = h.BroadcastMessage(h.server.GetPulse(), OpUserMessage, broadcastMsg)

	return nil
}
