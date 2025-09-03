package blazewavepulse

import (
	"hash/fnv"
)

// manager manages user sessions with 32 buckets
type manager struct {
	buckets    []*bucket
	bucketMask int
}

// newManager creates a new session manager with custom bucket count
func newManager(bucketCount int) *manager {
	sm := &manager{
		buckets:    make([]*bucket, bucketCount),
		bucketMask: bucketCount - 1,
	}

	for i := 0; i < bucketCount; i++ {
		sm.buckets[i] = newBucket()
	}

	return sm
}

// getBucket returns the bucket for a given key
func (sm *manager) getBucket(key string) *bucket {
	h := fnv.New32a()
	h.Write([]byte(key))
	hash := h.Sum32()
	return sm.buckets[hash&uint32(sm.bucketMask)]
}

// Put adds a user session
func (sm *manager) Put(key string, session *Session) {
	bucket := sm.getBucket(key)
	bucket.Put(key, session)
}

// Get retrieves a user session
func (sm *manager) Get(key string) (*Session, bool) {
	bucket := sm.getBucket(key)
	return bucket.Get(key)
}

// Delete removes a user session
func (sm *manager) Delete(key string) {
	bucket := sm.getBucket(key)
	bucket.Delete(key)
}

// Exists checks if a user session exists
func (sm *manager) Exists(key string) bool {
	bucket := sm.getBucket(key)
	return bucket.Exists(key)
}

// Count returns the total number of sessions
func (sm *manager) Count() int {
	total := 0
	for _, bucket := range sm.buckets {
		total += bucket.Count()
	}
	return total
}

// GetBucketStats returns statistics for each bucket
func (sm *manager) GetBucketStats() []int {
	stats := make([]int, len(sm.buckets))
	for i, bucket := range sm.buckets {
		stats[i] = bucket.Count()
	}
	return stats
}

// GetAllKeys returns all user IDs across all buckets
func (sm *manager) GetAllKeys() []string {
	var allKeys []string
	for _, bucket := range sm.buckets {
		keys := bucket.GetKeys()
		allKeys = append(allKeys, keys...)
	}
	return allKeys
}

// GetAllSessions returns all sessions across all buckets
func (sm *manager) GetAllSessions() map[string]*Session {
	allSessions := make(map[string]*Session)
	for _, bucket := range sm.buckets {
		sessions := bucket.GetAll()
		for key, session := range sessions {
			allSessions[key] = session
		}
	}
	return allSessions
}

// Clear removes all sessions from all buckets
func (sm *manager) Clear() {
	for _, bucket := range sm.buckets {
		bucket.mu.Lock()
		bucket.sessions = make(map[string]*Session)
		bucket.mu.Unlock()
	}
}

// GetBucketCount returns the number of buckets
func (sm *manager) GetBucketCount() int {
	return len(sm.buckets)
}
