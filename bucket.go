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

// Put adds a session to the bucket
func (sb *bucket) Put(key string, session *Session) {
	sb.mu.Lock()
	defer sb.mu.Unlock()
	sb.sessions[key] = session
}

// Get retrieves a session from the bucket
func (sb *bucket) Get(key string) (*Session, bool) {
	sb.mu.RLock()
	defer sb.mu.RUnlock()
	session, exists := sb.sessions[key]
	return session, exists
}

// Delete removes a session from the bucket
func (sb *bucket) Delete(key string) {
	sb.mu.Lock()
	defer sb.mu.Unlock()
	delete(sb.sessions, key)
}

// Count returns the number of sessions in the bucket
func (sb *bucket) Count() int {
	sb.mu.RLock()
	defer sb.mu.RUnlock()
	return len(sb.sessions)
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
