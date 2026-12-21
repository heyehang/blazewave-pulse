package internal

import (
	"context"
	"log"
	"time"

	blazewavepulse "github.com/heyehang/blazewave-pulse/v2"
)

// MessageHandler defines the interface for handling different message operations
type MessageHandler interface {
	Handle(ctx context.Context, session *blazewavepulse.Session, body []byte) error
	GetOperation() int32
}

// MessageHandlerRegistry manages message handlers using Command pattern
type MessageHandlerRegistry struct {
	handlers map[int32]MessageHandler
	encoder  ProtocolEncoder
}

// NewMessageHandlerRegistry creates a new message handler registry
func NewMessageHandlerRegistry(encoder ProtocolEncoder) *MessageHandlerRegistry {
	return &MessageHandlerRegistry{
		handlers: make(map[int32]MessageHandler),
		encoder:  encoder,
	}
}

// RegisterHandler registers a message handler for a specific operation
func (r *MessageHandlerRegistry) RegisterHandler(handler MessageHandler) {
	r.handlers[handler.GetOperation()] = handler
}

// HandleMessage processes incoming messages using registered handlers
func (r *MessageHandlerRegistry) HandleMessage(ctx context.Context, session *blazewavepulse.Session, operation int32, body []byte) error {
	handler, exists := r.handlers[operation]
	if !exists {
		log.Printf("❌ Unknown operation: %d", operation)
		return r.sendError(session, "Unknown operation type")
	}

	return handler.Handle(ctx, session, body)
}

// sendError sends an error message to the session
func (r *MessageHandlerRegistry) sendError(session *blazewavepulse.Session, message string) error {
	errorMsg := map[string]string{
		"content": message,
		"time":    TimeNow(),
	}

	payload, err := r.encoder.Encode(OpError, errorMsg)
	if err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	return session.SendBinary(ctx, 1, OpError, int32(time.Now().Unix()), payload)
}

// BaseHandler provides common functionality for message handlers
type BaseHandler struct {
	operation int32
	encoder   ProtocolEncoder
}

// NewBaseHandler creates a new base handler
func NewBaseHandler(operation int32, encoder ProtocolEncoder) *BaseHandler {
	return &BaseHandler{
		operation: operation,
		encoder:   encoder,
	}
}

// GetOperation returns the operation code for this handler
func (h *BaseHandler) GetOperation() int32 {
	return h.operation
}

// SendMessage sends a message to a specific session
func (h *BaseHandler) SendMessage(session *blazewavepulse.Session, operation int32, data interface{}) error {
	payload, err := h.encoder.Encode(operation, data)
	if err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	return session.SendBinary(ctx, 1, operation, int32(time.Now().Unix()), payload)
}

// BroadcastMessage broadcasts a message to all sessions
func (h *BaseHandler) BroadcastMessage(pulse *blazewavepulse.BlazeWavePulse, operation int32, data interface{}) error {
	payload, err := h.encoder.Encode(operation, data)
	if err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	return pulse.Broadcast(ctx, &blazewavepulse.Proto{
		Version:   1,
		Operation: operation,
		Sequence:  int32(time.Now().Unix()),
		Body:      payload,
	})
}

// BroadcastOthersMessage broadcasts a message to all sessions except the sender
func (h *BaseHandler) BroadcastOthersMessage(pulse *blazewavepulse.BlazeWavePulse, operation int32, data interface{}, excludeSessionKey string) error {
	payload, err := h.encoder.Encode(operation, data)
	if err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	return pulse.BroadcastOthers(ctx, &blazewavepulse.Proto{
		Version:   1,
		Operation: operation,
		Sequence:  int32(time.Now().Unix()),
		Body:      payload,
	}, excludeSessionKey)
}
