package blazewavepulse

import (
	"context"
	"net/http"
	"sync"
	"time"
)

type Session struct {
	metaData map[string]any
	rwmutex  sync.RWMutex

	tags map[string]struct{}

	request   *http.Request
	createdAt time.Time

	outbound RingBufferInterface

	key  string
	conn ConnInterface
	done chan struct{}
}

func newSessionWithConfig(conn ConnInterface, req *http.Request, tags map[string]struct{}, metaData map[string]any, config *SessionConfig) *Session {
	return newSessionWithConfigAndInterfaces(conn, req, tags, metaData, config, NewRing(config.RingConfig.RingSize))
}

func newSessionWithConfigAndInterfaces(conn ConnInterface, req *http.Request, tags map[string]struct{}, metaData map[string]any, config *SessionConfig, ring RingBufferInterface) *Session {
	if metaData == nil {
		metaData = make(map[string]any)
	}

	if tags == nil {
		tags = make(map[string]struct{})
	}

	session := &Session{
		metaData: metaData,
		tags:     tags,

		request:   req,
		createdAt: time.Now(),

		outbound: ring,

		key:  generateSessionKey(),
		conn: conn,
		done: make(chan struct{}),
	}

	go session.writeLoopWithConfig(config)

	return session
}

// SendBinary sends binary proto data to the session
func (s *Session) SendBinary(ctx context.Context, version, operation, sequence int32, body []byte) error {
	msg, err := s.outbound.Set()
	if err != nil {
		return err
	}

	msg.Init(version, operation, sequence, body)

	s.outbound.SetAdv()
	return nil
}

// writeLoopWithConfig writes messages to the session with custom configuration
func (s *Session) writeLoopWithConfig(config *SessionConfig) {
	ctx := context.Background()
	sleepDuration := config.WriteLoopSleepDuration

	for {
		select {
		case <-s.done:
			return
		default:
			msg, err := s.outbound.Get()
			if err != nil {
				time.Sleep(sleepDuration)
				continue
			}

			if err := msg.WriteConn(ctx, s.conn); err != nil {
				s.outbound.GetAdv()
				continue
			}

			s.outbound.GetAdv()
		}
	}
}

// Close closes the session
func (s *Session) Close() {
	select {
	case <-s.done:
		// Already closed
		return
	default:
		close(s.done)
	}
	if s.conn != nil {
		_ = s.conn.Close()
	}
}

// Set is used to store a new key/value pair exclusively for this session.
// It also lazy initializes s.Keys if it was not used previously.
func (s *Session) Set(key string, value any) {
	s.rwmutex.Lock()
	defer s.rwmutex.Unlock()

	if s.metaData == nil {
		s.metaData = make(map[string]any)
	}

	s.metaData[key] = value
}

// Get returns the value for the given key, ie: (value, true).
// If the value does not exists it returns (nil, false)
func (s *Session) Get(key string) (value any, exists bool) {
	s.rwmutex.RLock()
	defer s.rwmutex.RUnlock()

	if s.metaData != nil {
		value, exists = s.metaData[key]
	}

	return
}

// MustGet returns the value for the given key if it exists, otherwise it panics.
func (s *Session) MustGet(key string) any {
	if value, exists := s.Get(key); exists {
		return value
	}

	panic("Key \"" + key + "\" does not exist")
}

// UnSet will delete the key and has no return value
func (s *Session) UnSet(key string) {
	s.rwmutex.Lock()
	defer s.rwmutex.Unlock()
	if s.metaData != nil {
		delete(s.metaData, key)
	}
}

// Key returns the session key
func (s *Session) Key() string {
	return s.key
}

// Tags returns the session tags
func (s *Session) Tags() map[string]struct{} {
	return s.tags
}

// Request returns the HTTP request
func (s *Session) Request() *http.Request {
	return s.request
}

// CreatedAt returns the session creation time
func (s *Session) CreatedAt() time.Time {
	return s.createdAt
}
