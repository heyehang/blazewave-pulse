package blazewavepulse

import (
	"fmt"
	"math"
	"net/http"
	"reflect"
	"sort"
	"sync"
	"testing"
	"time"
)

// Helper function to create a mock session for manager testing
func createMockSessionForManager(key string) *Session {
	req, _ := http.NewRequest("GET", "https://github.com/heyehang", nil)
	return &Session{
		metaData:  make(map[string]any),
		tags:      make(map[string]struct{}),
		request:   req,
		createdAt: time.Now(),
		key:       key,
		done:      make(chan struct{}),
	}
}

func TestNewManager(t *testing.T) {
	tests := []struct {
		name        string
		bucketCount int
		expectError bool
	}{
		{
			name:        "Default bucket count",
			bucketCount: DefaultBuckets,
			expectError: false,
		},
		{
			name:        "Small bucket count",
			bucketCount: 4,
			expectError: false,
		},
		{
			name:        "Large bucket count",
			bucketCount: 128,
			expectError: false,
		},
		{
			name:        "Single bucket",
			bucketCount: 1,
			expectError: false,
		},
		{
			name:        "Power of 2 - 8",
			bucketCount: 8,
			expectError: false,
		},
		{
			name:        "Power of 2 - 64",
			bucketCount: 64,
			expectError: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			manager := newManager(tt.bucketCount)

			if manager == nil {
				t.Fatal("newManager returned nil")
			}

			if len(manager.buckets) != int(tt.bucketCount) {
				t.Errorf("Expected %d buckets, got %d", tt.bucketCount, len(manager.buckets))
			}

			expectedMask := tt.bucketCount - 1
			if manager.bucketMask != expectedMask {
				t.Errorf("Expected bucket mask %d, got %d", expectedMask, manager.bucketMask)
			}

			// Verify all buckets are initialized
			for i, bucket := range manager.buckets {
				if bucket == nil {
					t.Errorf("Bucket %d is nil", i)
				}
			}
		})
	}
}

func TestManager_GetBucket(t *testing.T) {
	manager := newManager(8) // Use small number for easier testing

	// Test that same key always returns same bucket
	key := "test-key"
	bucket1 := manager.getBucket(key)
	bucket2 := manager.getBucket(key)

	if bucket1 != bucket2 {
		t.Error("Same key should always return the same bucket")
	}

	// Test that bucket is within valid range
	bucketIndex := -1
	for i, bucket := range manager.buckets {
		if bucket == bucket1 {
			bucketIndex = i
			break
		}
	}

	if bucketIndex < 0 || bucketIndex >= len(manager.buckets) {
		t.Errorf("Bucket index %d is out of range [0, %d)", bucketIndex, len(manager.buckets))
	}
}

func TestManager_PutAndGet(t *testing.T) {
	manager := newManager(DefaultBuckets)

	tests := []struct {
		key     string
		session *Session
	}{
		{"user1", createMockSessionForManager("user1")},
		{"user2", createMockSessionForManager("user2")},
		{"user3", createMockSessionForManager("user3")},
		{"", createMockSessionForManager("")}, // Edge case: empty key
		{"very-long-key-with-special-chars-!@#$%^&*()", createMockSessionForManager("long-key")},
	}

	// Put sessions
	for _, tt := range tests {
		manager.Put(tt.key, tt.session)
	}

	// Get and verify sessions
	for _, tt := range tests {
		session, exists := manager.Get(tt.key)
		if !exists {
			t.Errorf("Session with key %s should exist", tt.key)
			continue
		}
		if session != tt.session {
			t.Errorf("Retrieved session for key %s is not the same as stored", tt.key)
		}
	}

	// Test getting non-existent session
	_, exists := manager.Get("non-existent")
	if exists {
		t.Error("Non-existent session should not exist")
	}
}

func TestManager_Delete(t *testing.T) {
	manager := newManager(DefaultBuckets)

	// Add some sessions
	sessions := map[string]*Session{
		"user1": createMockSessionForManager("user1"),
		"user2": createMockSessionForManager("user2"),
		"user3": createMockSessionForManager("user3"),
	}

	for key, session := range sessions {
		manager.Put(key, session)
	}

	// Verify all sessions exist
	for key := range sessions {
		if !manager.Exists(key) {
			t.Errorf("Session %s should exist before deletion", key)
		}
	}

	// Delete one session
	manager.Delete("user2")

	// Verify user2 is deleted
	if manager.Exists("user2") {
		t.Error("Session user2 should be deleted")
	}

	// Verify other sessions still exist
	if !manager.Exists("user1") {
		t.Error("Session user1 should still exist")
	}
	if !manager.Exists("user3") {
		t.Error("Session user3 should still exist")
	}

	// Delete non-existent session (should not panic)
	manager.Delete("non-existent")
}

func TestManager_Exists(t *testing.T) {
	manager := newManager(DefaultBuckets)

	// Test non-existent session
	if manager.Exists("non-existent") {
		t.Error("Non-existent session should not exist")
	}

	// Add a session
	session := createMockSessionForManager("test-user")
	manager.Put("test-user", session)

	// Test existing session
	if !manager.Exists("test-user") {
		t.Error("Existing session should exist")
	}

	// Delete and test again
	manager.Delete("test-user")
	if manager.Exists("test-user") {
		t.Error("Deleted session should not exist")
	}
}

func TestManager_Count(t *testing.T) {
	manager := newManager(DefaultBuckets)

	// Initial count should be 0
	if count := manager.Count(); count != 0 {
		t.Errorf("Initial count should be 0, got %d", count)
	}

	// Add sessions
	sessionCount := 10
	for i := 0; i < sessionCount; i++ {
		key := fmt.Sprintf("user%d", i)
		session := createMockSessionForManager(key)
		manager.Put(key, session)
	}

	// Count should match
	if count := manager.Count(); count != sessionCount {
		t.Errorf("Count should be %d, got %d", sessionCount, count)
	}

	// Delete some sessions
	manager.Delete("user0")
	manager.Delete("user5")

	expectedCount := sessionCount - 2
	if count := manager.Count(); count != expectedCount {
		t.Errorf("Count should be %d after deletions, got %d", expectedCount, count)
	}

	// Clear all
	manager.Clear()
	if count := manager.Count(); count != 0 {
		t.Errorf("Count should be 0 after clear, got %d", count)
	}
}

func TestManager_GetBucketStats(t *testing.T) {
	manager := newManager(4) // Use small number for easier testing

	// Initial stats should be all zeros
	stats := manager.GetBucketStats()
	if len(stats) != 4 {
		t.Errorf("Expected 4 bucket stats, got %d", len(stats))
	}

	for i, count := range stats {
		if count != 0 {
			t.Errorf("Initial bucket %d count should be 0, got %d", i, count)
		}
	}

	// Add sessions and check distribution
	sessionCount := 20
	for i := 0; i < sessionCount; i++ {
		key := fmt.Sprintf("user%d", i)
		session := createMockSessionForManager(key)
		manager.Put(key, session)
	}

	stats = manager.GetBucketStats()
	totalFromStats := 0
	for _, count := range stats {
		totalFromStats += count
	}

	if totalFromStats != sessionCount {
		t.Errorf("Total from bucket stats (%d) should equal session count (%d)", totalFromStats, sessionCount)
	}

	// Verify no bucket is empty (with reasonable session count)
	// This is probabilistic, but with 20 sessions across 4 buckets, it's very likely all will have sessions
	emptyBuckets := 0
	for _, count := range stats {
		if count == 0 {
			emptyBuckets++
		}
	}

	// We allow some empty buckets, but not all
	if emptyBuckets == len(stats) {
		t.Error("All buckets are empty, hash distribution might be broken")
	}
}

func TestManager_GetAllKeys(t *testing.T) {
	manager := newManager(DefaultBuckets)

	// Empty manager should return empty slice
	keys := manager.GetAllKeys()
	if len(keys) != 0 {
		t.Errorf("Empty manager should return 0 keys, got %d", len(keys))
	}

	// Add sessions
	expectedKeys := []string{"user1", "user2", "user3", "admin", "guest"}
	for _, key := range expectedKeys {
		session := createMockSessionForManager(key)
		manager.Put(key, session)
	}

	// Get all keys
	allKeys := manager.GetAllKeys()

	// Sort both slices for comparison
	sort.Strings(expectedKeys)
	sort.Strings(allKeys)

	if !reflect.DeepEqual(allKeys, expectedKeys) {
		t.Errorf("GetAllKeys() = %v, want %v", allKeys, expectedKeys)
	}
}

func TestManager_GetAllSessions(t *testing.T) {
	manager := newManager(DefaultBuckets)

	// Empty manager should return empty map
	sessions := manager.GetAllSessions()
	if len(sessions) != 0 {
		t.Errorf("Empty manager should return 0 sessions, got %d", len(sessions))
	}

	// Add sessions
	expectedSessions := make(map[string]*Session)
	keys := []string{"user1", "user2", "user3"}
	for _, key := range keys {
		session := createMockSessionForManager(key)
		manager.Put(key, session)
		expectedSessions[key] = session
	}

	// Get all sessions
	allSessions := manager.GetAllSessions()

	if len(allSessions) != len(expectedSessions) {
		t.Errorf("GetAllSessions() returned %d sessions, want %d", len(allSessions), len(expectedSessions))
	}

	// Verify each session
	for key, expectedSession := range expectedSessions {
		session, exists := allSessions[key]
		if !exists {
			t.Errorf("Session with key %s not found in GetAllSessions()", key)
			continue
		}
		if session != expectedSession {
			t.Errorf("Session for key %s is not the same as expected", key)
		}
	}
}

func TestManager_Clear(t *testing.T) {
	manager := newManager(DefaultBuckets)

	// Add multiple sessions
	sessionCount := 50
	for i := 0; i < sessionCount; i++ {
		key := fmt.Sprintf("user%d", i)
		session := createMockSessionForManager(key)
		manager.Put(key, session)
	}

	// Verify sessions are added
	if count := manager.Count(); count != sessionCount {
		t.Errorf("Expected %d sessions before clear, got %d", sessionCount, count)
	}

	// Clear all sessions
	manager.Clear()

	// Verify all sessions are removed
	if count := manager.Count(); count != 0 {
		t.Errorf("Expected 0 sessions after clear, got %d", count)
	}

	// Verify bucket stats are all zeros
	stats := manager.GetBucketStats()
	for i, count := range stats {
		if count != 0 {
			t.Errorf("Bucket %d should have 0 sessions after clear, got %d", i, count)
		}
	}

	// Verify GetAllKeys returns empty slice
	keys := manager.GetAllKeys()
	if len(keys) != 0 {
		t.Errorf("GetAllKeys() should return empty slice after clear, got %d keys", len(keys))
	}

	// Verify GetAllSessions returns empty map
	sessions := manager.GetAllSessions()
	if len(sessions) != 0 {
		t.Errorf("GetAllSessions() should return empty map after clear, got %d sessions", len(sessions))
	}
}

func TestManager_GetBucketCount(t *testing.T) {
	tests := []int{1, 4, 8, 16, 32, 64, 128}

	for _, bucketCount := range tests {
		t.Run(fmt.Sprintf("BucketCount_%d", bucketCount), func(t *testing.T) {
			manager := newManager(bucketCount)

			if count := manager.GetBucketCount(); count != int(bucketCount) {
				t.Errorf("GetBucketCount() = %d, want %d", count, bucketCount)
			}
		})
	}
}

func TestManager_ConcurrentAccess(t *testing.T) {
	manager := newManager(DefaultBuckets)

	const numGoroutines = 50
	const numOperations = 1000

	var wg sync.WaitGroup

	// Concurrent Put operations
	wg.Add(numGoroutines)
	for i := 0; i < numGoroutines; i++ {
		go func(id int) {
			defer wg.Done()
			for j := 0; j < numOperations; j++ {
				key := fmt.Sprintf("user-%d-%d", id, j)
				session := createMockSessionForManager(key)
				manager.Put(key, session)
			}
		}(i)
	}

	// Concurrent Get operations
	wg.Add(numGoroutines)
	for i := 0; i < numGoroutines; i++ {
		go func(id int) {
			defer wg.Done()
			for j := 0; j < numOperations; j++ {
				key := fmt.Sprintf("user-%d-%d", id, j)
				manager.Get(key)
			}
		}(i)
	}

	// Concurrent Exists operations
	wg.Add(numGoroutines)
	for i := 0; i < numGoroutines; i++ {
		go func(id int) {
			defer wg.Done()
			for j := 0; j < numOperations; j++ {
				key := fmt.Sprintf("user-%d-%d", id, j)
				manager.Exists(key)
			}
		}(i)
	}

	// Concurrent Delete operations
	wg.Add(numGoroutines)
	for i := 0; i < numGoroutines; i++ {
		go func(id int) {
			defer wg.Done()
			for j := 0; j < numOperations/10; j++ { // Delete fewer to avoid deleting non-existent
				key := fmt.Sprintf("user-%d-%d", id, j)
				manager.Delete(key)
			}
		}(i)
	}

	// Concurrent Count operations
	wg.Add(numGoroutines)
	for i := 0; i < numGoroutines; i++ {
		go func() {
			defer wg.Done()
			for j := 0; j < numOperations/10; j++ {
				manager.Count()
			}
		}()
	}

	wg.Wait()

	// Test should complete without race conditions or panics
	finalCount := manager.Count()
	t.Logf("Final session count after concurrent operations: %d", finalCount)
}

func TestManager_HashDistribution(t *testing.T) {
	manager := newManager(8) // Use small number for easier analysis

	// Add many sessions to test hash distribution
	sessionCount := 1000
	for i := 0; i < sessionCount; i++ {
		key := fmt.Sprintf("user%d", i)
		session := createMockSessionForManager(key)
		manager.Put(key, session)
	}

	stats := manager.GetBucketStats()

	// Calculate distribution statistics
	total := 0
	for _, count := range stats {
		total += count
	}

	if total != sessionCount {
		t.Errorf("Total sessions in buckets (%d) != expected (%d)", total, sessionCount)
	}

	// Calculate mean and variance
	mean := float64(total) / float64(len(stats))
	variance := 0.0
	for _, count := range stats {
		diff := float64(count) - mean
		variance += diff * diff
	}
	variance /= float64(len(stats))

	stdDev := math.Sqrt(variance)

	// For a good hash function, standard deviation should be reasonably small
	// compared to the mean (coefficient of variation < 0.5 is generally good)
	coefficientOfVariation := stdDev / mean

	t.Logf("Hash distribution stats: mean=%.2f, stddev=%.2f, cv=%.2f", mean, stdDev, coefficientOfVariation)

	// This is a heuristic test - if distribution is too skewed, the hash function might be problematic
	if coefficientOfVariation > 0.8 {
		t.Logf("Warning: Hash distribution may be skewed (CV=%.2f > 0.8)", coefficientOfVariation)
	}

	// Ensure no bucket is completely empty with many sessions
	for i, count := range stats {
		if count == 0 {
			t.Errorf("Bucket %d is empty with %d total sessions - hash distribution issue", i, sessionCount)
		}
	}
}

func TestManager_EdgeCases(t *testing.T) {
	t.Run("Operations on empty manager", func(t *testing.T) {
		manager := newManager(DefaultBuckets)

		// All operations should be safe on empty manager
		_, exists := manager.Get("any-key")
		if exists {
			t.Error("Get should return false for empty manager")
		}

		if manager.Exists("any-key") {
			t.Error("Exists should return false for empty manager")
		}

		manager.Delete("any-key") // Should not panic

		if count := manager.Count(); count != 0 {
			t.Errorf("Count should be 0 for empty manager, got %d", count)
		}

		keys := manager.GetAllKeys()
		if len(keys) != 0 {
			t.Error("GetAllKeys should return empty slice for empty manager")
		}

		sessions := manager.GetAllSessions()
		if len(sessions) != 0 {
			t.Error("GetAllSessions should return empty map for empty manager")
		}
	})

	t.Run("Duplicate key operations", func(t *testing.T) {
		manager := newManager(DefaultBuckets)

		session1 := createMockSessionForManager("user1")
		session2 := createMockSessionForManager("user1") // Same key, different session

		// Put first session
		manager.Put("test-key", session1)

		retrieved, exists := manager.Get("test-key")
		if !exists || retrieved != session1 {
			t.Error("First session should be retrievable")
		}

		// Put second session with same key (should overwrite)
		manager.Put("test-key", session2)

		retrieved, exists = manager.Get("test-key")
		if !exists || retrieved != session2 {
			t.Error("Second session should overwrite first")
		}

		// Count should still be 1
		if count := manager.Count(); count != 1 {
			t.Errorf("Count should be 1 after overwrite, got %d", count)
		}
	})

	t.Run("Nil session handling", func(t *testing.T) {
		manager := newManager(DefaultBuckets)

		// Put nil session (should be allowed)
		manager.Put("nil-session", nil)

		session, exists := manager.Get("nil-session")
		if !exists {
			t.Error("Nil session should exist")
		}
		if session != nil {
			t.Error("Retrieved session should be nil")
		}

		if !manager.Exists("nil-session") {
			t.Error("Nil session should exist according to Exists()")
		}

		if count := manager.Count(); count != 1 {
			t.Errorf("Count should include nil session, got %d", count)
		}
	})
}

// Benchmark tests
func BenchmarkManager_Put(b *testing.B) {
	manager := newManager(DefaultBuckets)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		key := fmt.Sprintf("user%d", i)
		session := createMockSessionForManager(key)
		manager.Put(key, session)
	}
}

func BenchmarkManager_Get(b *testing.B) {
	manager := newManager(DefaultBuckets)

	// Pre-populate with sessions
	for i := 0; i < 10000; i++ {
		key := fmt.Sprintf("user%d", i)
		session := createMockSessionForManager(key)
		manager.Put(key, session)
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		key := fmt.Sprintf("user%d", i%10000)
		manager.Get(key)
	}
}

func BenchmarkManager_Exists(b *testing.B) {
	manager := newManager(DefaultBuckets)

	// Pre-populate with sessions
	for i := 0; i < 10000; i++ {
		key := fmt.Sprintf("user%d", i)
		session := createMockSessionForManager(key)
		manager.Put(key, session)
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		key := fmt.Sprintf("user%d", i%10000)
		manager.Exists(key)
	}
}

func BenchmarkManager_Count(b *testing.B) {
	manager := newManager(DefaultBuckets)

	// Pre-populate with sessions
	for i := 0; i < 1000; i++ {
		key := fmt.Sprintf("user%d", i)
		session := createMockSessionForManager(key)
		manager.Put(key, session)
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		manager.Count()
	}
}

func BenchmarkManager_GetBucket(b *testing.B) {
	manager := newManager(DefaultBuckets)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		key := fmt.Sprintf("user%d", i)
		manager.getBucket(key)
	}
}

func BenchmarkManager_ConcurrentReadWrite(b *testing.B) {
	manager := newManager(DefaultBuckets)

	// Pre-populate
	for i := 0; i < 1000; i++ {
		key := fmt.Sprintf("user%d", i)
		session := createMockSessionForManager(key)
		manager.Put(key, session)
	}

	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		i := 0
		for pb.Next() {
			key := fmt.Sprintf("user%d", i%1000)
			if i%2 == 0 {
				manager.Get(key)
			} else {
				session := createMockSessionForManager(key)
				manager.Put(key, session)
			}
			i++
		}
	})
}
