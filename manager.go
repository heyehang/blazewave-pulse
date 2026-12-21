package blazewavepulse

import (
	"runtime"
	"sync"
	"sync/atomic"
)

// manager manages user sessions with 32 buckets
type manager struct {
	// mu serializes mutations and snapshot rebuilds, so a rebuilt snapshot
	// reflects every earlier bucket change and the tag index matches the buckets.
	mu         sync.Mutex
	buckets    []*bucket
	bucketMask int
	count      atomic.Int32
	// version is bumped under mu on every mutation. Put and Delete stay O(1);
	// the O(N) snapshot is rebuilt only when a reader finds it stale.
	version  atomic.Uint64
	snapshot atomic.Pointer[sessionSnapshot]
	tagMu    sync.RWMutex
	tags     map[string]map[*Session]struct{}
}

type sessionSnapshot struct {
	version  uint64
	sessions []*Session
}

// newManager creates a new session manager with custom bucket count
func newManager(bucketCount int) *manager {
	sm := &manager{
		buckets:    make([]*bucket, bucketCount),
		bucketMask: bucketCount - 1,
		tags:       make(map[string]map[*Session]struct{}),
	}

	for i := 0; i < bucketCount; i++ {
		sm.buckets[i] = newBucket()
	}
	sm.snapshot.Store(&sessionSnapshot{})

	return sm
}

func hashKey(key string) uint32 {
	h := uint32(2166136261)
	for i := 0; i < len(key); i++ {
		h ^= uint32(key[i])
		h *= 16777619
	}
	return h
}

// getBucket returns the bucket for a given key
func (sm *manager) getBucket(key string) *bucket {
	return sm.buckets[hashKey(key)&uint32(sm.bucketMask)]
}

// Put adds a user session
func (sm *manager) Put(key string, session *Session) {
	sm.mu.Lock()
	defer sm.mu.Unlock()
	bucket := sm.getBucket(key)
	if prev, replaced := bucket.Put(key, session); replaced {
		sm.unindexTags(prev)
	} else {
		sm.count.Add(1)
	}
	sm.indexTags(session)
	sm.version.Add(1)
}

// Get retrieves a user session
func (sm *manager) Get(key string) (*Session, bool) {
	bucket := sm.getBucket(key)
	return bucket.Get(key)
}

// Delete removes a user session
func (sm *manager) Delete(key string) {
	sm.mu.Lock()
	defer sm.mu.Unlock()
	bucket := sm.getBucket(key)
	session, ok := bucket.Delete(key)
	if !ok {
		return
	}
	sm.unindexTags(session)
	sm.count.Add(-1)
	sm.version.Add(1)
}

// Exists checks if a user session exists
func (sm *manager) Exists(key string) bool {
	bucket := sm.getBucket(key)
	return bucket.Exists(key)
}

// Count returns the total number of sessions
func (sm *manager) Count() int {
	return int(sm.count.Load())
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

// sessions returns every session registered before the call. The slice is
// shared and must not be modified.
func (sm *manager) sessions() []*Session {
	if snap := sm.snapshot.Load(); snap.version == sm.version.Load() {
		return snap.sessions
	}
	sm.mu.Lock()
	defer sm.mu.Unlock()
	if snap := sm.snapshot.Load(); snap.version == sm.version.Load() {
		return snap.sessions
	}
	return sm.rebuildSnapshotLocked()
}

// Range visits each session. The callback must not call back into the manager.
func (sm *manager) Range(fn func(*Session) bool) {
	for _, session := range sm.sessions() {
		if !fn(session) {
			return
		}
	}
}

// RangeParallel visits every session. Goroutine count follows GOMAXPROCS.
// The callback must be safe to run concurrently.
func (sm *manager) RangeParallel(fn func(*Session)) {
	sessions := sm.sessions()
	if len(sessions) == 0 {
		return
	}
	workers := runtime.GOMAXPROCS(0)
	if workers < 1 {
		workers = 1
	}
	if workers > len(sessions) {
		workers = len(sessions)
	}
	if workers == 1 {
		for _, session := range sessions {
			fn(session)
		}
		return
	}
	var wg sync.WaitGroup
	chunk := (len(sessions) + workers - 1) / workers
	for start := 0; start < len(sessions); start += chunk {
		end := start + chunk
		if end > len(sessions) {
			end = len(sessions)
		}
		wg.Add(1)
		go func(part []*Session) {
			defer wg.Done()
			for _, session := range part {
				fn(session)
			}
		}(sessions[start:end])
	}
	wg.Wait()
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
	sm.mu.Lock()
	defer sm.mu.Unlock()
	for _, bucket := range sm.buckets {
		bucket.mu.Lock()
		bucket.sessions = make(map[string]*Session)
		bucket.mu.Unlock()
	}
	sm.tagMu.Lock()
	sm.tags = make(map[string]map[*Session]struct{})
	sm.tagMu.Unlock()
	sm.count.Store(0)
	sm.snapshot.Store(&sessionSnapshot{version: sm.version.Add(1)})
}

// GetBucketCount returns the number of buckets
func (sm *manager) GetBucketCount() int {
	return len(sm.buckets)
}

// rebuildSnapshotLocked must be called with sm.mu held.
func (sm *manager) rebuildSnapshotLocked() []*Session {
	sessions := make([]*Session, 0, max(sm.Count(), 0))
	for _, bucket := range sm.buckets {
		bucket.mu.RLock()
		for _, session := range bucket.sessions {
			sessions = append(sessions, session)
		}
		bucket.mu.RUnlock()
	}
	sm.snapshot.Store(&sessionSnapshot{version: sm.version.Load(), sessions: sessions})
	return sessions
}

func (sm *manager) indexTags(session *Session) {
	if session == nil || len(session.tags) == 0 {
		return
	}
	sm.tagMu.Lock()
	defer sm.tagMu.Unlock()
	for tag := range session.tags {
		set := sm.tags[tag]
		if set == nil {
			set = make(map[*Session]struct{})
			sm.tags[tag] = set
		}
		set[session] = struct{}{}
	}
}

func (sm *manager) unindexTags(session *Session) {
	if session == nil || len(session.tags) == 0 {
		return
	}
	sm.tagMu.Lock()
	defer sm.tagMu.Unlock()
	for tag := range session.tags {
		set := sm.tags[tag]
		if set == nil {
			continue
		}
		delete(set, session)
		if len(set) == 0 {
			delete(sm.tags, tag)
		}
	}
}

func (sm *manager) taggedSessions(tags []string) []*Session {
	sm.tagMu.RLock()
	defer sm.tagMu.RUnlock()
	seen := make(map[*Session]struct{})
	var out []*Session
	for _, tag := range tags {
		for session := range sm.tags[tag] {
			if _, ok := seen[session]; ok {
				continue
			}
			seen[session] = struct{}{}
			out = append(out, session)
		}
	}
	return out
}
