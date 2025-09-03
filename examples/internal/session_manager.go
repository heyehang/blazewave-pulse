package internal

import (
	"sync"
)

// SessionManager manages user sessions using Observer pattern
type SessionManager struct {
	connections map[string]string // sessionKey -> userID
	mu          sync.RWMutex
	observers   []SessionObserver
}

// SessionObserver defines the interface for session events
type SessionObserver interface {
	OnUserJoined(userID string, sessionKey string)
	OnUserLeft(userID string, sessionKey string)
	OnUserListChanged(users []string)
}

// NewSessionManager creates a new session manager
func NewSessionManager() *SessionManager {
	return &SessionManager{
		connections: make(map[string]string),
		observers:   make([]SessionObserver, 0),
	}
}

// AddObserver adds a session observer
func (sm *SessionManager) AddObserver(observer SessionObserver) {
	sm.mu.Lock()
	defer sm.mu.Unlock()
	sm.observers = append(sm.observers, observer)
}

// RemoveObserver removes a session observer
func (sm *SessionManager) RemoveObserver(observer SessionObserver) {
	sm.mu.Lock()
	defer sm.mu.Unlock()
	for i, obs := range sm.observers {
		if obs == observer {
			sm.observers = append(sm.observers[:i], sm.observers[i+1:]...)
			break
		}
	}
}

// RegisterUser registers a user with a session
func (sm *SessionManager) RegisterUser(sessionKey, userID string) {
	sm.mu.Lock()
	defer sm.mu.Unlock()

	oldUserID := sm.connections[sessionKey]
	sm.connections[sessionKey] = userID

	// Notify observers
	for _, observer := range sm.observers {
		if oldUserID == "" {
			observer.OnUserJoined(userID, sessionKey)
		}
		observer.OnUserListChanged(sm.getAllUserIDsUnsafe())
	}
}

// UnregisterUser unregisters a user session
func (sm *SessionManager) UnregisterUser(sessionKey string) {
	sm.mu.Lock()
	defer sm.mu.Unlock()

	userID := sm.connections[sessionKey]
	if userID != "" {
		delete(sm.connections, sessionKey)

		// Notify observers
		for _, observer := range sm.observers {
			observer.OnUserLeft(userID, sessionKey)
			observer.OnUserListChanged(sm.getAllUserIDsUnsafe())
		}
	}
}

// GetUserID returns the user ID for a session key
func (sm *SessionManager) GetUserID(sessionKey string) (string, bool) {
	sm.mu.RLock()
	defer sm.mu.RUnlock()
	userID, exists := sm.connections[sessionKey]
	return userID, exists
}

// GetAllUserIDs returns all connected user IDs
func (sm *SessionManager) GetAllUserIDs() []string {
	sm.mu.RLock()
	defer sm.mu.RUnlock()
	return sm.getAllUserIDsUnsafe()
}

// getAllUserIDsUnsafe returns all user IDs without locking (must be called with lock held)
func (sm *SessionManager) getAllUserIDsUnsafe() []string {
	var users []string
	for _, user := range sm.connections {
		if user != "" {
			users = append(users, user)
		}
	}
	return users
}

// GetSessionCount returns the number of registered sessions
func (sm *SessionManager) GetSessionCount() int {
	sm.mu.RLock()
	defer sm.mu.RUnlock()
	return len(sm.connections)
}

// Clear removes all sessions
func (sm *SessionManager) Clear() {
	sm.mu.Lock()
	defer sm.mu.Unlock()
	sm.connections = make(map[string]string)
}
