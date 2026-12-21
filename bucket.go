package blazewavepulse

import (
	"sync"
)

// bucket represents a bucket for managing user sessions
type bucket struct {
	mu       sync.RWMutex
	sessions map[string]*Session // key -> session
}

// newBucket creates a new session bucket
func newBucket() *bucket {
	return &bucket{
		sessions: make(map[string]*Session),
	}
}

// Put adds a session to the bucket. replaced is true when key already existed.
func (sb *bucket) Put(key string, session *Session) (prev *Session, replaced bool) {
	sb.mu.Lock()
	defer sb.mu.Unlock()
	prev, replaced = sb.sessions[key]
	sb.sessions[key] = session
	return prev, replaced
}

// Get retrieves a session from the bucket
func (sb *bucket) Get(key string) (*Session, bool) {
	sb.mu.RLock()
	defer sb.mu.RUnlock()
	session, exists := sb.sessions[key]
	return session, exists
}

// Delete removes a session from the bucket
func (sb *bucket) Delete(key string) (*Session, bool) {
	sb.mu.Lock()
	defer sb.mu.Unlock()
	session, ok := sb.sessions[key]
	if ok {
		delete(sb.sessions, key)
	}
	return session, ok
}

// Count returns the number of sessions in the bucket
func (sb *bucket) Count() int {
	sb.mu.RLock()
	defer sb.mu.RUnlock()
	return len(sb.sessions)
}

// Range visits sessions in the bucket. Returning false stops the walk.
// The callback runs without the bucket lock so it may close or delete sessions.
func (sb *bucket) Range(fn func(*Session) bool) bool {
	sb.mu.RLock()
	n := len(sb.sessions)
	sessions := borrowSessionSlice(n)
	for _, session := range sb.sessions {
		sessions = append(sessions, session)
	}
	sb.mu.RUnlock()
	ok := true
	for _, session := range sessions {
		if !fn(session) {
			ok = false
			break
		}
	}
	releaseSessionSlice(sessions)
	return ok
}

// GetAll returns all sessions in the bucket
func (sb *bucket) GetAll() map[string]*Session {
	sb.mu.RLock()
	defer sb.mu.RUnlock()

	result := make(map[string]*Session, len(sb.sessions))
	for key, session := range sb.sessions {
		result[key] = session
	}
	return result
}

// Exists checks if a user session exists in the bucket
func (sb *bucket) Exists(key string) bool {
	sb.mu.RLock()
	defer sb.mu.RUnlock()
	_, exists := sb.sessions[key]
	return exists
}

// GetKeys returns all user IDs in the bucket
func (sb *bucket) GetKeys() []string {
	sb.mu.RLock()
	defer sb.mu.RUnlock()

	keys := make([]string, 0, len(sb.sessions))
	for key := range sb.sessions {
		keys = append(keys, key)
	}
	return keys
}
