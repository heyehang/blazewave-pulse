package blazewavepulse

import (
	"context"
	"net/http"
	"time"
)

// SessionInterface defines the contract for session operations
type SessionInterface interface {
	// Proto operations
	SendBinary(ctx context.Context, version, operation, sequence int32, body []byte) error

	// Session lifecycle
	Close()

	// Metadata operations
	Set(key string, value any)
	Get(key string) (value any, exists bool)
	MustGet(key string) any
	UnSet(key string)

	// Session properties (read-only)
	Key() string
	Tags() map[string]struct{}
	Request() *http.Request
	CreatedAt() time.Time
}

// ConnInterface abstracts the underlying connection for testing
type ConnInterface interface {
	WriteMessage(ctx context.Context, messageType int, header []byte, body []byte) error
	Close() error
	RemoteAddr() string
	LocalAddr() string
}

// MessageWriterInterface abstracts proto writing operations
type MessageWriterInterface interface {
	WriteConn(ctx context.Context, conn ConnInterface) error
}

// SessionFactoryInterface abstracts session creation for dependency injection
type SessionFactoryInterface interface {
	CreateSession(conn ConnInterface, req *http.Request, tags map[string]struct{}, metaData map[string]any, config *SessionConfig) SessionInterface
}

// RingBufferInterface abstracts the ring buffer for testing
type RingBufferInterface interface {
	Set() (*Proto, error)
	SetAdv()
	Get() (*Proto, error)
	GetAdv()
	Size() int
	Capacity() int
	Reset()
}
