package blazewavepulse

import (
	"fmt"
	"net/http"
	"reflect"
	"sort"
	"sync"
	"testing"
	"time"
)

// createMockSession creates a mock session for testing
func createMockSession(key string) *Session {
	// Create a minimal session for testing
	return &Session{
		metaData:  make(map[string]any),
		tags:      make(map[string]struct{}),
		request:   &http.Request{},
		createdAt: time.Now(),
		outbound:  NewRing(7),
		key:       key,
		conn:      nil, // Mock connection
		done:      make(chan struct{}),
	}
}

func TestNewBucket(t *testing.T) {
	bucket := newBucket()

	if bucket == nil {
		t.Fatal("newBucket() returned nil")
	}

	if bucket.sessions == nil {
		t.Error("bucket.sessions is nil")
	}

	if len(bucket.sessions) != 0 {
		t.Errorf("Expected empty bucket, got %d sessions", len(bucket.sessions))
	}
}

func TestBucket_Put(t *testing.T) {
	bucket := newBucket()
	session := createMockSession("test-key")

	// Test putting a session
	bucket.Put("test-key", session)

	if len(bucket.sessions) != 1 {
		t.Errorf("Expected 1 session, got %d", len(bucket.sessions))
	}

	storedSession, exists := bucket.sessions["test-key"]
	if !exists {
		t.Error("Session not found after Put")
	}

	if storedSession != session {
		t.Error("Stored session is not the same as put session")
	}
}

func TestBucket_Get(t *testing.T) {
	bucket := newBucket()
	session := createMockSession("test-key")

	// Test getting non-existent session
	_, exists := bucket.Get("non-existent")
	if exists {
		t.Error("Expected false for non-existent session")
	}

	// Put a session and test getting it
	bucket.Put("test-key", session)

	retrievedSession, exists := bucket.Get("test-key")
	if !exists {
		t.Error("Expected true for existing session")
	}

	if retrievedSession != session {
		t.Error("Retrieved session is not the same as stored session")
	}
}

func TestBucket_Delete(t *testing.T) {
	bucket := newBucket()
	session := createMockSession("test-key")

	// Put a session
	bucket.Put("test-key", session)
	if len(bucket.sessions) != 1 {
		t.Error("Session not added")
	}

	// Delete the session
	bucket.Delete("test-key")
	if len(bucket.sessions) != 0 {
		t.Errorf("Expected 0 sessions after delete, got %d", len(bucket.sessions))
	}

	// Test deleting non-existent session (should not panic)
	bucket.Delete("non-existent")
	if len(bucket.sessions) != 0 {
		t.Error("Deleting non-existent session changed bucket state")
	}
}

func TestBucket_Count(t *testing.T) {
	bucket := newBucket()

	// Test empty bucket
	if count := bucket.Count(); count != 0 {
		t.Errorf("Expected count 0, got %d", count)
	}

	// Add sessions and test count
	for i := 0; i < 5; i++ {
		key := string(rune('a' + i))
		session := createMockSession(key)
		bucket.Put(key, session)

		expectedCount := i + 1
		if count := bucket.Count(); count != expectedCount {
			t.Errorf("Expected count %d, got %d", expectedCount, count)
		}
	}
}

func TestBucket_Exists(t *testing.T) {
	bucket := newBucket()
	session := createMockSession("test-key")

	// Test non-existent session
	if bucket.Exists("test-key") {
		t.Error("Expected false for non-existent session")
	}

	// Put session and test existence
	bucket.Put("test-key", session)
	if !bucket.Exists("test-key") {
		t.Error("Expected true for existing session")
	}

	// Delete session and test non-existence
	bucket.Delete("test-key")
	if bucket.Exists("test-key") {
		t.Error("Expected false for deleted session")
	}
}

func TestBucket_GetAll(t *testing.T) {
	bucket := newBucket()

	// Test empty bucket
	all := bucket.GetAll()
	if len(all) != 0 {
		t.Errorf("Expected empty map, got %d entries", len(all))
	}

	// Add multiple sessions
	sessions := make(map[string]*Session)
	for i := 0; i < 3; i++ {
		key := string(rune('a' + i))
		session := createMockSession(key)
		sessions[key] = session
		bucket.Put(key, session)
	}

	// Get all sessions
	all = bucket.GetAll()
	if len(all) != 3 {
		t.Errorf("Expected 3 sessions, got %d", len(all))
	}

	// Verify all sessions are present and correct
	for key, expectedSession := range sessions {
		if actualSession, exists := all[key]; !exists {
			t.Errorf("Session %s not found in GetAll result", key)
		} else if actualSession != expectedSession {
			t.Errorf("Session %s mismatch in GetAll result", key)
		}
	}

	// Verify the returned map is a copy (not the original)
	all["new-key"] = createMockSession("new-key")
	if bucket.Count() != 3 {
		t.Error("GetAll should return a copy, not the original map")
	}
}

func TestBucket_GetKeys(t *testing.T) {
	bucket := newBucket()

	// Test empty bucket
	keys := bucket.GetKeys()
	if len(keys) != 0 {
		t.Errorf("Expected empty slice, got %d keys", len(keys))
	}

	// Add multiple sessions
	expectedKeys := []string{"apple", "banana", "cherry"}
	for _, key := range expectedKeys {
		session := createMockSession(key)
		bucket.Put(key, session)
	}

	// Get all keys
	keys = bucket.GetKeys()
	if len(keys) != len(expectedKeys) {
		t.Errorf("Expected %d keys, got %d", len(expectedKeys), len(keys))
	}

	// Sort both slices for comparison
	sort.Strings(keys)
	sort.Strings(expectedKeys)

	if !reflect.DeepEqual(keys, expectedKeys) {
		t.Errorf("Expected keys %v, got %v", expectedKeys, keys)
	}
}

func TestBucket_ConcurrentAccess(t *testing.T) {
	bucket := newBucket()
	const numGoroutines = 100
	const numOperations = 1000

	var wg sync.WaitGroup

	// Concurrent Put operations
	wg.Add(numGoroutines)
	for i := 0; i < numGoroutines; i++ {
		go func(id int) {
			defer wg.Done()
			for j := 0; j < numOperations; j++ {
				key := string(rune('a'+(id%26))) + string(rune('0'+(j%10)))
				session := createMockSession(key)
				bucket.Put(key, session)
			}
		}(i)
	}

	// Concurrent Get operations
	wg.Add(numGoroutines)
	for i := 0; i < numGoroutines; i++ {
		go func(id int) {
			defer wg.Done()
			for j := 0; j < numOperations; j++ {
				key := string(rune('a'+(id%26))) + string(rune('0'+(j%10)))
				bucket.Get(key)
			}
		}(i)
	}

	// Concurrent Count and Exists operations
	wg.Add(numGoroutines)
	for i := 0; i < numGoroutines; i++ {
		go func(id int) {
			defer wg.Done()
			for j := 0; j < numOperations/10; j++ {
				bucket.Count()
				key := string(rune('a'+(id%26))) + string(rune('0'+(j%10)))
				bucket.Exists(key)
			}
		}(i)
	}

	wg.Wait()

	// Test should complete without race conditions or panics
	finalCount := bucket.Count()
	if finalCount < 0 {
		t.Error("Final count should not be negative")
	}
}

func TestBucket_EdgeCases(t *testing.T) {
	bucket := newBucket()

	// Test with empty string key
	session := createMockSession("")
	bucket.Put("", session)

	retrievedSession, exists := bucket.Get("")
	if !exists {
		t.Error("Should be able to store session with empty string key")
	}
	if retrievedSession != session {
		t.Error("Retrieved session with empty key should match stored session")
	}

	// Test overwriting existing session
	session1 := createMockSession("key1")
	session2 := createMockSession("key2")

	bucket.Put("same-key", session1)
	bucket.Put("same-key", session2)

	if bucket.Count() != 2 { // empty key + same-key
		t.Errorf("Expected 2 sessions after overwrite, got %d", bucket.Count())
	}

	retrievedSession, exists = bucket.Get("same-key")
	if !exists {
		t.Error("Session should exist after overwrite")
	}
	if retrievedSession != session2 {
		t.Error("Should retrieve the latest session after overwrite")
	}
}

func TestBucket_MemoryManagement(t *testing.T) {
	bucket := newBucket()

	// Add many sessions with unique keys
	const numSessions = 1000
	keys := make([]string, numSessions)
	for i := 0; i < numSessions; i++ {
		key := fmt.Sprintf("session-%04d", i)
		keys[i] = key
		session := createMockSession(key)
		bucket.Put(key, session)
	}

	if bucket.Count() != numSessions {
		t.Errorf("Expected %d sessions, got %d", numSessions, bucket.Count())
	}

	// Delete all sessions
	for _, key := range keys {
		bucket.Delete(key)
	}

	if bucket.Count() != 0 {
		t.Errorf("Expected 0 sessions after deleting all, got %d", bucket.Count())
	}

	// Verify bucket is truly empty
	all := bucket.GetAll()
	if len(all) != 0 {
		t.Error("GetAll should return empty map after deleting all sessions")
	}
}

func BenchmarkBucket_Put(b *testing.B) {
	bucket := newBucket()
	session := createMockSession("benchmark-key")

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		key := string(rune('a'+(i%26))) + string(rune('0'+((i/26)%10)))
		bucket.Put(key, session)
	}
}

func BenchmarkBucket_Get(b *testing.B) {
	bucket := newBucket()
	session := createMockSession("benchmark-key")

	// Pre-populate bucket
	for i := 0; i < 1000; i++ {
		key := string(rune('a'+(i%26))) + string(rune('0'+((i/26)%10)))
		bucket.Put(key, session)
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		key := string(rune('a'+(i%26))) + string(rune('0'+((i/26)%10)))
		bucket.Get(key)
	}
}

func BenchmarkBucket_Count(b *testing.B) {
	bucket := newBucket()
	session := createMockSession("benchmark-key")

	// Pre-populate bucket
	for i := 0; i < 1000; i++ {
		key := string(rune('a'+(i%26))) + string(rune('0'+((i/26)%10)))
		bucket.Put(key, session)
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		bucket.Count()
	}
}

func TestBucket_RangeCanDelete(t *testing.T) {
	bucket := newBucket()
	session := createMockSession("gone")
	bucket.Put("gone", session)
	done := make(chan struct{})
	go func() {
		bucket.Range(func(s *Session) bool {
			bucket.Delete(s.Key())
			return true
		})
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Range deadlocked while deleting a session")
	}
	if bucket.Count() != 0 {
		t.Fatalf("count = %d", bucket.Count())
	}
}

func BenchmarkBucket_ConcurrentReadWrite(b *testing.B) {
	bucket := newBucket()
	session := createMockSession("benchmark-key")

	b.RunParallel(func(pb *testing.PB) {
		i := 0
		for pb.Next() {
			key := string(rune('a'+(i%26))) + string(rune('0'+((i/26)%10)))
			if i%2 == 0 {
				bucket.Put(key, session)
			} else {
				bucket.Get(key)
			}
			i++
		}
	})
}

func TestSessionSliceReused(t *testing.T) {
	first := borrowSessionSlice(16)
	if cap(first) != 16 {
		t.Fatalf("cap = %d, want 16", cap(first))
	}
	first = append(first, &Session{})
	data := &first[:1][0]
	releaseSessionSlice(first)
	second := borrowSessionSlice(16)
	if len(second) != 0 || cap(second) != 16 {
		t.Fatalf("len/cap = %d/%d, want 0/16", len(second), cap(second))
	}
	if &second[:1][0] != data {
		t.Fatal("released slice was not reused")
	}
	if second[:1][0] != nil {
		t.Fatal("released slice kept a session pointer")
	}
	releaseSessionSlice(second)
}
