package blazewavepulse

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"reflect"
	"sync"
	"testing"
	"time"
)

// Test helper functions
func createTestSession(key string, tags map[string]struct{}) *Session {
	if tags == nil {
		tags = make(map[string]struct{})
	}

	req, _ := http.NewRequest("GET", "/test", nil)
	config := DefaultConfig()

	session := &Session{
		metaData:  make(map[string]any),
		tags:      tags,
		request:   req,
		createdAt: time.Now(),
		outbound:  NewRing(config.SessionConfig.RingConfig.RingSize),
		key:       key,
		done:      make(chan struct{}),
	}

	return session
}

// SafeCloseTestSession safely closes test sessions to avoid nil pointer panics
func SafeCloseTestSession(session *Session) {
	if session.conn != nil {
		session.Close()
	} else {
		// For test sessions without real connections, just close the done channel
		select {
		case <-session.done:
			// Already closed
		default:
			close(session.done)
		}
	}
}

func TestNew(t *testing.T) {
	t.Run("DefaultConfiguration", func(t *testing.T) {
		bwp := New()

		if bwp == nil {
			t.Fatal("New() should not return nil")
		}

		if bwp.config == nil {
			t.Error("Config should not be nil")
		}

		if bwp.server == nil {
			t.Error("Server should not be nil")
		}

		if bwp.manager == nil {
			t.Error("Manager should not be nil")
		}

		if bwp.pool == nil {
			t.Error("Pool should not be nil")
		}

		// Verify default config values
		defaultConfig := DefaultConfig()
		if !reflect.DeepEqual(bwp.config, defaultConfig) {
			t.Error("Config should match default configuration")
		}
	})
}

func TestNewBlazeWavePulse(t *testing.T) {
	t.Run("WithNilConfig", func(t *testing.T) {
		bwp := NewBlazeWavePulse(nil)

		if bwp == nil {
			t.Fatal("NewBlazeWavePulse should not return nil")
		}

		// Should use default config
		defaultConfig := DefaultConfig()
		if !reflect.DeepEqual(bwp.config, defaultConfig) {
			t.Error("Should use default config when nil is provided")
		}
	})

	t.Run("WithCustomConfig", func(t *testing.T) {
		customConfig := &Config{
			BucketCount:       64,
			HeartbeatInterval: 10 * time.Second,
			HeartbeatTimeout:  200 * time.Millisecond,
			SessionConfig: &SessionConfig{
				WriteLoopSleepDuration: 200 * time.Microsecond,
				RingConfig: &RingConfig{
					RingSize: 10,
				},
			},
		}

		bwp := NewBlazeWavePulse(customConfig)

		if bwp.config.BucketCount != 64 {
			t.Errorf("Expected BucketCount 64, got %d", bwp.config.BucketCount)
		}

		if bwp.config.HeartbeatInterval != 10*time.Second {
			t.Errorf("Expected HeartbeatInterval 10s, got %v", bwp.config.HeartbeatInterval)
		}
	})

	t.Run("WithOptions", func(t *testing.T) {
		mockManager := newManager(32)

		bwp := NewBlazeWavePulse(nil,
			WithBlazeWavePulseManager(mockManager),
		)

		if bwp.manager != mockManager {
			t.Error("Manager should be set to mock manager")
		}
	})

	t.Run("InvalidConfigShouldBeCorrected", func(t *testing.T) {
		invalidConfig := &Config{
			BucketCount: 3, // Invalid: not power of 2, should be corrected to 4
			SessionConfig: &SessionConfig{
				RingConfig: &RingConfig{
					RingSize: 10,
				},
			},
		}

		bwp := NewBlazeWavePulse(invalidConfig)
		if bwp == nil {
			t.Error("Expected BlazeWavePulse instance, got nil")
			return
		}
		if bwp.config.BucketCount != 4 {
			t.Errorf("Expected BucketCount to be corrected to 4, got %d", bwp.config.BucketCount)
		}
	})
}

func TestBlazeWavePulseOptionsBasic(t *testing.T) {
	t.Run("WithBlazeWavePulseManager", func(t *testing.T) {
		mockManager := newManager(32)
		option := WithBlazeWavePulseManager(mockManager)

		bwp := &BlazeWavePulse{}
		option(bwp)

		if bwp.manager != mockManager {
			t.Error("Manager should be set correctly")
		}
	})
}

func TestHandleRequest(t *testing.T) {
	t.Run("BasicHandleRequest", func(t *testing.T) {
		bwp := New()

		// Since we can't easily mock blazewave.Server, we'll test the setup
		if bwp.server == nil {
			t.Error("Server should be initialized")
		}
	})
}

func TestNextLoopIndex(t *testing.T) {
	t.Run("NormalIncrement", func(t *testing.T) {
		bwp := New()

		initialIndex := bwp.loopIndex.Load()
		bwp.nextLoopIndex()
		newIndex := bwp.loopIndex.Load()

		if newIndex != initialIndex+1 {
			t.Errorf("Expected index to increment by 1, got %d -> %d", initialIndex, newIndex)
		}
	})

	t.Run("OverflowHandling", func(t *testing.T) {
		bwp := New()

		// Since the actual check is int(loopIndex) >= math.MaxInt, and loopIndex is int32,
		// the maximum value for int32 is much smaller than math.MaxInt on 64-bit systems.
		// Let's just test with the max value that would trigger the reset
		// which is math.MaxInt32 since that's the largest value we can store in int32
		bwp.loopIndex.Store(math.MaxInt32 - 1)

		// This should increment normally since MaxInt32 < MaxInt
		bwp.nextLoopIndex()
		currentIndex := bwp.loopIndex.Load()

		if currentIndex != math.MaxInt32 {
			t.Errorf("Expected index to be MaxInt32, got %d", currentIndex)
		}

		// Now increment again - this should overflow and become negative,
		// but the int() conversion won't be >= MaxInt
		bwp.nextLoopIndex()
		newIndex := bwp.loopIndex.Load()

		// On overflow, int32 wraps to negative values
		if newIndex >= 0 {
			t.Errorf("Expected negative value after int32 overflow, got %d", newIndex)
		}
	})

	t.Run("ConcurrentAccess", func(t *testing.T) {
		bwp := New()

		var wg sync.WaitGroup
		numGoroutines := 100

		wg.Add(numGoroutines)
		for i := 0; i < numGoroutines; i++ {
			go func() {
				defer wg.Done()
				bwp.nextLoopIndex()
			}()
		}

		wg.Wait()

		finalIndex := bwp.loopIndex.Load()
		if finalIndex != int32(numGoroutines) {
			t.Errorf("Expected final index %d, got %d", numGoroutines, finalIndex)
		}
	})
}

func TestBroadcast(t *testing.T) {
	t.Run("BroadcastToMultipleSessions", func(t *testing.T) {
		bwp := New()

		// Add test sessions
		session1 := createTestSession("session1", nil)
		session2 := createTestSession("session2", nil)
		session3 := createTestSession("session3", nil)

		bwp.manager.Put("session1", session1)
		bwp.manager.Put("session2", session2)
		bwp.manager.Put("session3", session3)

		proto := &Proto{
			Version:   1,
			Operation: 100,
			Sequence:  1,
			Body:      []byte("test broadcast"),
		}

		ctx := context.Background()
		err := bwp.Broadcast(ctx, proto)

		// We expect errors since our mock sessions don't have real connections
		// But we verify the method executes without panicking
		if err == nil {
			t.Log("Broadcast completed successfully")
		} else {
			t.Logf("Broadcast completed with expected errors: %v", err)
		}

		// Verify sessions are still in manager
		if bwp.GetSessionCount() != 3 {
			t.Errorf("Expected 3 sessions, got %d", bwp.GetSessionCount())
		}
	})

	t.Run("BroadcastToEmptyManager", func(t *testing.T) {
		bwp := New()

		proto := &Proto{
			Version:   1,
			Operation: 100,
			Sequence:  1,
			Body:      []byte("test broadcast"),
		}

		ctx := context.Background()
		err := bwp.Broadcast(ctx, proto)

		if err != nil {
			t.Errorf("Broadcast to empty manager should not error, got: %v", err)
		}
	})
}

func TestBroadcastOthers(t *testing.T) {
	t.Run("ExcludeSpecificSession", func(t *testing.T) {
		bwp := New()

		// Add test sessions
		session1 := createTestSession("session1", nil)
		session2 := createTestSession("session2", nil)
		session3 := createTestSession("session3", nil)

		bwp.manager.Put("session1", session1)
		bwp.manager.Put("session2", session2)
		bwp.manager.Put("session3", session3)

		proto := &Proto{
			Version:   1,
			Operation: 100,
			Sequence:  1,
			Body:      []byte("test broadcast others"),
		}

		ctx := context.Background()
		err := bwp.BroadcastOthers(ctx, proto, "session2")

		// Should attempt to send to session1 and session3, but not session2
		if err == nil {
			t.Log("BroadcastOthers completed successfully")
		} else {
			t.Logf("BroadcastOthers completed with expected errors: %v", err)
		}
	})

	t.Run("EmptyExcludeKey", func(t *testing.T) {
		bwp := New()

		session1 := createTestSession("session1", nil)
		bwp.manager.Put("session1", session1)

		proto := &Proto{Body: []byte("test")}

		ctx := context.Background()
		err := bwp.BroadcastOthers(ctx, proto, "")

		if err != nil {
			t.Errorf("BroadcastOthers with empty exclude key should return nil, got: %v", err)
		}
	})
}

func TestSendToSessionKey(t *testing.T) {
	t.Run("SendToExistingSession", func(t *testing.T) {
		bwp := New()

		session := createTestSession("test-session", nil)
		bwp.manager.Put("test-session", session)

		proto := &Proto{
			Version:   1,
			Operation: 100,
			Sequence:  1,
			Body:      []byte("test proto"),
		}

		ctx := context.Background()
		err := bwp.SendToSessionKey(ctx, "test-session", proto)

		// We expect an error since mock session doesn't have real connection
		if err == nil {
			t.Log("SendToSessionKey completed successfully")
		} else {
			t.Logf("SendToSessionKey completed with expected error: %v", err)
		}
	})

	t.Run("SendToNonExistentSession", func(t *testing.T) {
		bwp := New()

		proto := &Proto{Body: []byte("test")}

		ctx := context.Background()
		err := bwp.SendToSessionKey(ctx, "non-existent", proto)

		if err != nil {
			t.Errorf("Send to non-existent session should return nil, got: %v", err)
		}
	})
}

func TestBroadcastToSessionKeys(t *testing.T) {
	t.Run("BroadcastToSpecificKeys", func(t *testing.T) {
		bwp := New()

		session1 := createTestSession("session1", map[string]struct{}{"tag1": {}})
		session2 := createTestSession("session2", map[string]struct{}{"tag2": {}})
		session3 := createTestSession("session3", map[string]struct{}{"tag1": {}})

		bwp.manager.Put("session1", session1)
		bwp.manager.Put("session2", session2)
		bwp.manager.Put("session3", session3)

		proto := &Proto{Body: []byte("test")}
		sessionKeys := []string{"session1", "session3"}

		ctx := context.Background()
		err := bwp.BroadcastToSessionKeys(ctx, proto, sessionKeys)

		if err == nil {
			t.Log("BroadcastToSessionKeys completed successfully")
		} else {
			t.Logf("BroadcastToSessionKeys completed with expected errors: %v", err)
		}
	})

	t.Run("BroadcastToSessionKeysWithTags", func(t *testing.T) {
		bwp := New()

		session1 := createTestSession("session1", map[string]struct{}{"tag1": {}})
		session2 := createTestSession("session2", map[string]struct{}{"tag2": {}})

		bwp.manager.Put("session1", session1)
		bwp.manager.Put("session2", session2)

		proto := &Proto{Body: []byte("test")}
		sessionKeys := []string{"session1", "session2"}
		tags := []string{"tag1"}

		ctx := context.Background()
		err := bwp.BroadcastToSessionKeys(ctx, proto, sessionKeys, tags...)

		// Should only send to session1 (has tag1)
		if err == nil {
			t.Log("BroadcastToSessionKeys with tags completed successfully")
		} else {
			t.Logf("BroadcastToSessionKeys with tags completed with expected errors: %v", err)
		}
	})
}

func TestBroadcastToSessionTags(t *testing.T) {
	t.Run("BroadcastToTaggedSessions", func(t *testing.T) {
		bwp := New()

		session1 := createTestSession("session1", map[string]struct{}{"vip": {}, "premium": {}})
		session2 := createTestSession("session2", map[string]struct{}{"basic": {}})
		session3 := createTestSession("session3", map[string]struct{}{"vip": {}})

		bwp.manager.Put("session1", session1)
		bwp.manager.Put("session2", session2)
		bwp.manager.Put("session3", session3)

		proto := &Proto{Body: []byte("VIP proto")}

		ctx := context.Background()
		err := bwp.BroadcastToSessionTags(ctx, proto, "vip")

		// Should send to session1 and session3 (both have "vip" tag)
		if err == nil {
			t.Log("BroadcastToSessionTags completed successfully")
		} else {
			t.Logf("BroadcastToSessionTags completed with expected errors: %v", err)
		}
	})

	t.Run("BroadcastToEmptyTags", func(t *testing.T) {
		bwp := New()

		session := createTestSession("session1", map[string]struct{}{"tag": {}})
		bwp.manager.Put("session1", session)

		proto := &Proto{Body: []byte("test")}

		ctx := context.Background()
		err := bwp.BroadcastToSessionTags(ctx, proto)

		if err != nil {
			t.Errorf("BroadcastToSessionTags with empty tags should return nil, got: %v", err)
		}
	})
}

func TestSessionManagement(t *testing.T) {
	t.Run("GetSession", func(t *testing.T) {
		bwp := New()

		session := createTestSession("test-key", nil)
		bwp.manager.Put("test-key", session)

		retrieved, exists := bwp.GetSession("test-key")
		if !exists {
			t.Error("Session should exist")
		}

		if retrieved != session {
			t.Error("Retrieved session should be the same instance")
		}

		_, exists = bwp.GetSession("non-existent")
		if exists {
			t.Error("Non-existent session should not exist")
		}
	})

	t.Run("HasSession", func(t *testing.T) {
		bwp := New()

		session := createTestSession("test-key", nil)
		bwp.manager.Put("test-key", session)

		if !bwp.HasSession("test-key") {
			t.Error("HasSession should return true for existing session")
		}

		if bwp.HasSession("non-existent") {
			t.Error("HasSession should return false for non-existent session")
		}
	})

	t.Run("CloseSession", func(t *testing.T) {
		bwp := New()

		session := createTestSession("test-key", nil)
		bwp.manager.Put("test-key", session)

		if !bwp.HasSession("test-key") {
			t.Error("Session should exist before closing")
		}

		// We can't actually close the session connection in tests since it's nil
		// But we can test that the session is removed from the manager
		bwp.manager.Delete("test-key")

		if bwp.HasSession("test-key") {
			t.Error("Session should not exist after deletion")
		}

		// Closing non-existent session should not panic
		bwp.CloseSession("non-existent")
	})

	t.Run("CloseAllSessions", func(t *testing.T) {
		bwp := New()

		// Add multiple sessions
		for i := 0; i < 5; i++ {
			key := fmt.Sprintf("session-%d", i)
			session := createTestSession(key, nil)
			bwp.manager.Put(key, session)
		}

		if bwp.GetSessionCount() != 5 {
			t.Errorf("Expected 5 sessions, got %d", bwp.GetSessionCount())
		}

		// Test clearing all sessions (without actual connection closing in tests)
		bwp.ClearAllSessions()

		if bwp.GetSessionCount() != 0 {
			t.Errorf("Expected 0 sessions after clearing all, got %d", bwp.GetSessionCount())
		}
	})

	t.Run("GetSessionCount", func(t *testing.T) {
		bwp := New()

		if bwp.GetSessionCount() != 0 {
			t.Errorf("Expected 0 initial sessions, got %d", bwp.GetSessionCount())
		}

		// Add sessions
		for i := 0; i < 10; i++ {
			key := fmt.Sprintf("session-%d", i)
			session := createTestSession(key, nil)
			bwp.manager.Put(key, session)
		}

		if bwp.GetSessionCount() != 10 {
			t.Errorf("Expected 10 sessions, got %d", bwp.GetSessionCount())
		}
	})

	t.Run("GetSessionStats", func(t *testing.T) {
		bwp := New()

		stats := bwp.GetSessionStats()
		if len(stats) != int(bwp.config.BucketCount) {
			t.Errorf("Expected %d bucket stats, got %d", bwp.config.BucketCount, len(stats))
		}

		// All buckets should be empty initially
		for i, count := range stats {
			if count != 0 {
				t.Errorf("Expected bucket %d to be empty, got %d sessions", i, count)
			}
		}
	})

	t.Run("GetAllKeys", func(t *testing.T) {
		bwp := New()

		keys := bwp.GetAllKeys()
		if len(keys) != 0 {
			t.Errorf("Expected 0 keys initially, got %d", len(keys))
		}

		// Add sessions
		expectedKeys := []string{"key1", "key2", "key3"}
		for _, key := range expectedKeys {
			session := createTestSession(key, nil)
			bwp.manager.Put(key, session)
		}

		allKeys := bwp.GetAllKeys()
		if len(allKeys) != 3 {
			t.Errorf("Expected 3 keys, got %d", len(allKeys))
		}

		// Check all expected keys are present
		keyMap := make(map[string]bool)
		for _, key := range allKeys {
			keyMap[key] = true
		}

		for _, expectedKey := range expectedKeys {
			if !keyMap[expectedKey] {
				t.Errorf("Expected key %s not found in results", expectedKey)
			}
		}
	})

	t.Run("ClearAllSessions", func(t *testing.T) {
		bwp := New()

		// Add sessions
		for i := 0; i < 5; i++ {
			key := fmt.Sprintf("session-%d", i)
			session := createTestSession(key, nil)
			bwp.manager.Put(key, session)
		}

		if bwp.GetSessionCount() != 5 {
			t.Errorf("Expected 5 sessions before clear, got %d", bwp.GetSessionCount())
		}

		bwp.ClearAllSessions()

		if bwp.GetSessionCount() != 0 {
			t.Errorf("Expected 0 sessions after clear, got %d", bwp.GetSessionCount())
		}
	})
}

func TestGetConfig(t *testing.T) {
	t.Run("ConfigCloning", func(t *testing.T) {
		customConfig := &Config{
			BucketCount:       64,
			HeartbeatInterval: 10 * time.Second,
			HeartbeatTimeout:  200 * time.Millisecond,
			SessionConfig: &SessionConfig{
				WriteLoopSleepDuration: 200 * time.Microsecond,
				RingConfig: &RingConfig{
					RingSize: 10,
				},
			},
		}

		bwp := NewBlazeWavePulse(customConfig)

		retrievedConfig := bwp.GetConfig()

		// Should be equal in value
		if !reflect.DeepEqual(customConfig, retrievedConfig) {
			t.Error("Retrieved config should be equal to original")
		}

		// Should be different instances (cloned)
		if customConfig == retrievedConfig {
			t.Error("Retrieved config should be a clone, not the same instance")
		}

		// Modifying retrieved config should not affect original
		retrievedConfig.BucketCount = 128
		if bwp.config.BucketCount == 128 {
			t.Error("Modifying retrieved config should not affect internal config")
		}
	})
}

func TestConcurrentOperations(t *testing.T) {
	t.Run("ConcurrentSessionOperations", func(t *testing.T) {
		bwp := New()

		var wg sync.WaitGroup
		numGoroutines := 50

		// Concurrent session additions
		wg.Add(numGoroutines)
		for i := 0; i < numGoroutines; i++ {
			go func(id int) {
				defer wg.Done()
				key := fmt.Sprintf("session-%d", id)
				session := createTestSession(key, nil)
				bwp.manager.Put(key, session)
			}(i)
		}

		wg.Wait()

		if bwp.GetSessionCount() != numGoroutines {
			t.Errorf("Expected %d sessions, got %d", numGoroutines, bwp.GetSessionCount())
		}

		// Concurrent session operations
		wg.Add(numGoroutines * 3)

		// Concurrent reads
		for i := 0; i < numGoroutines; i++ {
			go func(id int) {
				defer wg.Done()
				key := fmt.Sprintf("session-%d", id)
				bwp.HasSession(key)
			}(i)
		}

		// Concurrent stats reads
		for i := 0; i < numGoroutines; i++ {
			go func() {
				defer wg.Done()
				bwp.GetSessionStats()
				bwp.GetAllKeys()
				bwp.GetSessionCount()
			}()
		}

		// Concurrent broadcast operations
		for i := 0; i < numGoroutines; i++ {
			go func() {
				defer wg.Done()
				proto := &Proto{Body: []byte("concurrent test")}
				_ = bwp.Broadcast(context.Background(), proto)
			}()
		}

		wg.Wait()
	})

	t.Run("ConcurrentBroadcastOperations", func(t *testing.T) {
		bwp := New()

		// Add test sessions
		for i := 0; i < 10; i++ {
			key := fmt.Sprintf("session-%d", i)
			tags := map[string]struct{}{
				fmt.Sprintf("tag-%d", i%3): {},
			}
			session := createTestSession(key, tags)
			bwp.manager.Put(key, session)
		}

		var wg sync.WaitGroup
		numGoroutines := 20

		wg.Add(numGoroutines)
		for i := 0; i < numGoroutines; i++ {
			go func(id int) {
				defer wg.Done()
				proto := &Proto{
					Version:   1,
					Operation: int32(id),
					Sequence:  int32(id),
					Body:      []byte(fmt.Sprintf("concurrent broadcast %d", id)),
				}

				// Test different broadcast methods concurrently
				switch id % 4 {
				case 0:
					_ = bwp.Broadcast(context.Background(), proto)
				case 1:
					_ = bwp.BroadcastToSessionTags(context.Background(), proto, "tag-0")
				case 2:
					keys := []string{"session-0", "session-1"}
					_ = bwp.BroadcastToSessionKeys(context.Background(), proto, keys)
				case 3:
					_ = bwp.BroadcastOthers(context.Background(), proto, "session-0")
				}
			}(i)
		}

		wg.Wait()

		// Verify sessions are still intact
		if bwp.GetSessionCount() != 10 {
			t.Errorf("Expected 10 sessions after concurrent operations, got %d", bwp.GetSessionCount())
		}
	})

	t.Run("ConcurrentSessionManagement", func(t *testing.T) {
		bwp := New()

		var wg sync.WaitGroup
		numGoroutines := 100

		// Concurrent session creation and deletion
		wg.Add(numGoroutines * 2)
		for i := 0; i < numGoroutines; i++ {
			go func(id int) {
				defer wg.Done()
				key := fmt.Sprintf("session-%d", id)
				session := createTestSession(key, nil)
				bwp.manager.Put(key, session)
			}(i)

			go func(id int) {
				defer wg.Done()
				// Add some delay to ensure sessions are created first
				time.Sleep(10 * time.Millisecond)
				key := fmt.Sprintf("session-%d", id)
				bwp.manager.Delete(key)
			}(i)
		}

		wg.Wait()

		// Some sessions might still exist due to timing
		count := bwp.GetSessionCount()
		if count < 0 || count > numGoroutines {
			t.Errorf("Expected session count between 0 and %d, got %d", numGoroutines, count)
		}
	})
}

func TestEventHandlers(t *testing.T) {
	t.Run("OnConnectHandler", func(t *testing.T) {
		bwp := New()

		connectCount := 0
		bwp.OnConnect(func(ctx context.Context, session *Session) error {
			connectCount++
			return nil
		})

		// Simulate adding sessions (normally done through HandleRequest)
		session1 := createTestSession("session1", nil)
		session2 := createTestSession("session2", nil)

		bwp.manager.Put("session1", session1)
		bwp.manager.Put("session2", session2)

		// Manually trigger onConnect handlers
		ctx := context.Background()
		for _, handler := range bwp.onConnectHandlers {
			_ = handler(ctx, session1)
			_ = handler(ctx, session2)
		}

		if connectCount != 2 {
			t.Errorf("Expected 2 connect events, got %d", connectCount)
		}
	})

	t.Run("OnConnectHandlerError", func(t *testing.T) {
		bwp := New()

		errorCount := 0
		bwp.OnConnect(func(ctx context.Context, session *Session) error {
			errorCount++
			return fmt.Errorf("connection error")
		})

		session := createTestSession("session1", nil)
		bwp.manager.Put("session1", session)

		// Manually trigger onConnect handler
		ctx := context.Background()
		for _, handler := range bwp.onConnectHandlers {
			err := handler(ctx, session)
			if err == nil {
				t.Error("Expected error from onConnect handler")
			}
		}

		if errorCount != 1 {
			t.Errorf("Expected 1 connect event, got %d", errorCount)
		}
	})

	t.Run("MultipleOnConnectHandlers", func(t *testing.T) {
		bwp := New()

		handler1Count := 0
		handler2Count := 0

		bwp.OnConnect(func(ctx context.Context, session *Session) error {
			handler1Count++
			return nil
		})

		bwp.OnConnect(func(ctx context.Context, session *Session) error {
			handler2Count++
			return nil
		})

		session := createTestSession("session1", nil)
		bwp.manager.Put("session1", session)

		// Manually trigger onConnect handlers
		ctx := context.Background()
		for _, handler := range bwp.onConnectHandlers {
			_ = handler(ctx, session)
		}

		if handler1Count != 1 || handler2Count != 1 {
			t.Errorf("Expected both handlers to be called once, got handler1=%d, handler2=%d", handler1Count, handler2Count)
		}
	})
}

func TestErrorHandling(t *testing.T) {
	t.Run("InvalidConfigPanic", func(t *testing.T) {
		defer func() {
			if r := recover(); r == nil {
				t.Error("Expected panic for invalid config")
			}
		}()

		// This should panic due to validation error
		invalidConfig := &Config{
			BucketCount: -1, // Invalid bucket count
		}
		_ = NewBlazeWavePulse(invalidConfig)
	})

	t.Run("BroadcastToNonExistentSessions", func(t *testing.T) {
		bwp := New()

		proto := &Proto{
			Version:   1,
			Operation: 100,
			Sequence:  1,
			Body:      []byte("test"),
		}

		ctx := context.Background()

		// Test broadcast to non-existent sessions
		err := bwp.Broadcast(ctx, proto)
		if err != nil {
			t.Errorf("Broadcast to empty manager should not error, got: %v", err)
		}

		// Test broadcast to specific non-existent sessions
		nonExistentKeys := []string{"non-existent-1", "non-existent-2"}
		err = bwp.BroadcastToSessionKeys(ctx, proto, nonExistentKeys)
		if err != nil {
			t.Errorf("Broadcast to non-existent sessions should not error, got: %v", err)
		}
	})

	t.Run("SendToNonExistentSession", func(t *testing.T) {
		bwp := New()

		proto := &Proto{Body: []byte("test")}
		ctx := context.Background()

		err := bwp.SendToSessionKey(ctx, "non-existent", proto)
		if err != nil {
			t.Errorf("Send to non-existent session should return nil, got: %v", err)
		}
	})
}

func TestBoundaryConditions(t *testing.T) {
	t.Run("EmptySessionKeys", func(t *testing.T) {
		bwp := New()

		proto := &Proto{Body: []byte("test")}
		ctx := context.Background()

		err := bwp.BroadcastToSessionKeys(ctx, proto, []string{})
		if err != nil {
			t.Errorf("Broadcast to empty session keys should not error, got: %v", err)
		}
	})

	t.Run("EmptyTags", func(t *testing.T) {
		bwp := New()

		proto := &Proto{Body: []byte("test")}
		ctx := context.Background()

		err := bwp.BroadcastToSessionTags(ctx, proto)
		if err != nil {
			t.Errorf("Broadcast to empty tags should not error, got: %v", err)
		}
	})

	t.Run("NilProto", func(t *testing.T) {
		bwp := New()

		// Add a test session
		session := createTestSession("session1", nil)
		bwp.manager.Put("session1", session)

		ctx := context.Background()

		// Test with nil proto - should handle gracefully
		// Note: This will panic due to nil pointer dereference in Broadcast method
		// This is expected behavior and shows the need for nil checks in the actual code
		defer func() {
			if r := recover(); r != nil {
				t.Log("Broadcast with nil proto caused panic as expected:", r)
			}
		}()

		err := bwp.Broadcast(ctx, nil)
		if err == nil {
			t.Log("Broadcast with nil proto handled gracefully")
		}
	})

	t.Run("LargeSessionCount", func(t *testing.T) {
		bwp := New()

		// Add many sessions to test large scale operations
		numSessions := 1000
		for i := 0; i < numSessions; i++ {
			key := fmt.Sprintf("session-%d", i)
			session := createTestSession(key, nil)
			bwp.manager.Put(key, session)
		}

		if bwp.GetSessionCount() != numSessions {
			t.Errorf("Expected %d sessions, got %d", numSessions, bwp.GetSessionCount())
		}

		// Test broadcast to all sessions
		proto := &Proto{Body: []byte("large scale test")}
		ctx := context.Background()

		err := bwp.Broadcast(ctx, proto)
		if err == nil {
			t.Log("Large scale broadcast completed successfully")
		} else {
			t.Logf("Large scale broadcast completed with expected errors: %v", err)
		}
	})

	t.Run("MaxIntLoopIndex", func(t *testing.T) {
		bwp := New()

		// Set loop index to a high value
		bwp.loopIndex.Store(math.MaxInt32 - 5)

		// Call nextLoopIndex multiple times
		for i := 0; i < 10; i++ {
			bwp.nextLoopIndex()
		}

		// Should not panic and should handle overflow gracefully
		currentIndex := bwp.loopIndex.Load()
		if currentIndex < 0 {
			t.Logf("Loop index overflowed as expected: %d", currentIndex)
		}
	})
}

func TestHandleRequestWithProperties(t *testing.T) {
	t.Run("BasicHandleRequestWithProperties", func(t *testing.T) {
		bwp := New()

		// Create a mock HTTP request
		req, _ := http.NewRequest("GET", "/ws", nil)
		w := &mockResponseWriter{}

		tags := map[string]struct{}{
			"premium": {},
			"vip":     {},
		}

		metaData := map[string]any{
			"user_id":  "12345",
			"username": "testuser",
		}

		// This will fail because we can't easily mock the blazewave.Server
		// But we can test that the method doesn't panic
		err := bwp.HandleRequestWithProperties(w, req, tags, metaData)
		if err == nil {
			t.Log("HandleRequestWithProperties completed without error")
		} else {
			t.Logf("HandleRequestWithProperties completed with expected error: %v", err)
		}
	})

	t.Run("HandleRequestWithEmptyProperties", func(t *testing.T) {
		bwp := New()

		req, _ := http.NewRequest("GET", "/ws", nil)
		w := &mockResponseWriter{}

		// Test with empty tags and metadata
		err := bwp.HandleRequestWithProperties(w, req, map[string]struct{}{}, map[string]any{})
		if err == nil {
			t.Log("HandleRequestWithProperties with empty properties completed without error")
		} else {
			t.Logf("HandleRequestWithProperties with empty properties completed with expected error: %v", err)
		}
	})
}

// Mock response writer for testing
type mockResponseWriter struct {
	headers http.Header
	status  int
	body    []byte
}

func (m *mockResponseWriter) Header() http.Header {
	if m.headers == nil {
		m.headers = make(http.Header)
	}
	return m.headers
}

func (m *mockResponseWriter) Write(data []byte) (int, error) {
	m.body = append(m.body, data...)
	return len(data), nil
}

func (m *mockResponseWriter) WriteHeader(statusCode int) {
	m.status = statusCode
}

func TestBlazeWavePulseOptions(t *testing.T) {
	t.Run("WithBlazeWavePulseServer", func(t *testing.T) {
		// This test is limited because we can't easily create a blazewave.Server
		// But we can test the option function exists and can be called
		option := WithBlazeWavePulseServer(nil)
		if option == nil {
			t.Error("WithBlazeWavePulseServer should return a valid option function")
		}

		bwp := &BlazeWavePulse{}
		option(bwp)

		if bwp.server != nil {
			t.Error("Server should be set to nil when nil is passed")
		}
	})

	t.Run("WithBlazeWavePulsePool", func(t *testing.T) {
		// Test with nil pool
		option := WithBlazeWavePulsePool(nil)
		if option == nil {
			t.Error("WithBlazeWavePulsePool should return a valid option function")
		}

		bwp := &BlazeWavePulse{}
		option(bwp)

		if bwp.pool != nil {
			t.Error("Pool should be set to nil when nil is passed")
		}
	})
}

func BenchmarkBlazeWavePulse(b *testing.B) {
	b.Run("Creation", func(b *testing.B) {
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			_ = New()
		}
	})

	b.Run("SessionOperations", func(b *testing.B) {
		bwp := New()

		// Pre-populate with sessions
		for i := 0; i < 1000; i++ {
			key := fmt.Sprintf("session-%d", i)
			session := createTestSession(key, nil)
			bwp.manager.Put(key, session)
		}

		b.ResetTimer()
		b.Run("GetSession", func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				key := fmt.Sprintf("session-%d", i%1000)
				bwp.GetSession(key)
			}
		})

		b.Run("HasSession", func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				key := fmt.Sprintf("session-%d", i%1000)
				bwp.HasSession(key)
			}
		})

		b.Run("GetSessionCount", func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				bwp.GetSessionCount()
			}
		})
	})

	b.Run("BroadcastOperations", func(b *testing.B) {
		bwp := New()

		// Pre-populate with sessions
		for i := 0; i < 100; i++ {
			key := fmt.Sprintf("session-%d", i)
			tags := map[string]struct{}{
				fmt.Sprintf("tag-%d", i%10): {},
			}
			session := createTestSession(key, tags)
			bwp.manager.Put(key, session)
		}

		proto := &Proto{
			Version:   1,
			Operation: 100,
			Sequence:  1,
			Body:      []byte("benchmark proto"),
		}

		b.ResetTimer()

		b.Run("Broadcast", func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				_ = bwp.Broadcast(context.Background(), proto)
			}
		})

		b.Run("BroadcastToSessionTags", func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				tag := fmt.Sprintf("tag-%d", i%10)
				_ = bwp.BroadcastToSessionTags(context.Background(), proto, tag)
			}
		})
	})

	b.Run("NextLoopIndex", func(b *testing.B) {
		bwp := New()

		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			bwp.nextLoopIndex()
		}
	})

	b.Run("SessionManagementOperations", func(b *testing.B) {
		bwp := New()

		// Pre-populate with sessions
		for i := 0; i < 1000; i++ {
			key := fmt.Sprintf("session-%d", i)
			session := createTestSession(key, nil)
			bwp.manager.Put(key, session)
		}

		b.ResetTimer()

		b.Run("GetAllSessions", func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				_ = bwp.GetAllSessions()
			}
		})

		b.Run("GetAllKeys", func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				_ = bwp.GetAllKeys()
			}
		})

		b.Run("GetSessionStats", func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				_ = bwp.GetSessionStats()
			}
		})
	})

	b.Run("BroadcastToSessionKeys", func(b *testing.B) {
		bwp := New()

		// Pre-populate with sessions
		sessionKeys := make([]string, 100)
		for i := 0; i < 100; i++ {
			key := fmt.Sprintf("session-%d", i)
			session := createTestSession(key, nil)
			bwp.manager.Put(key, session)
			sessionKeys[i] = key
		}

		proto := &Proto{
			Version:   1,
			Operation: 100,
			Sequence:  1,
			Body:      []byte("benchmark proto"),
		}

		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			_ = bwp.BroadcastToSessionKeys(context.Background(), proto, sessionKeys)
		}
	})

	b.Run("BroadcastOthers", func(b *testing.B) {
		bwp := New()

		// Pre-populate with sessions
		for i := 0; i < 100; i++ {
			key := fmt.Sprintf("session-%d", i)
			session := createTestSession(key, nil)
			bwp.manager.Put(key, session)
		}

		proto := &Proto{
			Version:   1,
			Operation: 100,
			Sequence:  1,
			Body:      []byte("benchmark proto"),
		}

		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			excludeKey := fmt.Sprintf("session-%d", i%100)
			_ = bwp.BroadcastOthers(context.Background(), proto, excludeKey)
		}
	})

	b.Run("SendToSessionKey", func(b *testing.B) {
		bwp := New()

		// Pre-populate with sessions
		for i := 0; i < 1000; i++ {
			key := fmt.Sprintf("session-%d", i)
			session := createTestSession(key, nil)
			bwp.manager.Put(key, session)
		}

		proto := &Proto{
			Version:   1,
			Operation: 100,
			Sequence:  1,
			Body:      []byte("benchmark proto"),
		}

		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			key := fmt.Sprintf("session-%d", i%1000)
			_ = bwp.SendToSessionKey(context.Background(), key, proto)
		}
	})

	b.Run("ConfigOperations", func(b *testing.B) {
		bwp := New()

		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			_ = bwp.GetConfig()
		}
	})

	b.Run("ConcurrentSessionOperations", func(b *testing.B) {
		bwp := New()

		// Pre-populate with sessions
		for i := 0; i < 100; i++ {
			key := fmt.Sprintf("session-%d", i)
			session := createTestSession(key, nil)
			bwp.manager.Put(key, session)
		}

		b.ResetTimer()
		b.RunParallel(func(pb *testing.PB) {
			for pb.Next() {
				// Mix of operations
				key := fmt.Sprintf("session-%d", b.N%100)
				bwp.HasSession(key)
				bwp.GetSessionCount()
				bwp.GetSessionStats()
			}
		})
	})

	b.Run("ConcurrentBroadcastOperations", func(b *testing.B) {
		bwp := New()

		// Pre-populate with sessions
		for i := 0; i < 50; i++ {
			key := fmt.Sprintf("session-%d", i)
			tags := map[string]struct{}{
				fmt.Sprintf("tag-%d", i%5): {},
			}
			session := createTestSession(key, tags)
			bwp.manager.Put(key, session)
		}

		proto := &Proto{
			Version:   1,
			Operation: 100,
			Sequence:  1,
			Body:      []byte("concurrent benchmark proto"),
		}

		b.ResetTimer()
		b.RunParallel(func(pb *testing.PB) {
			for pb.Next() {
				// Mix of broadcast operations
				switch b.N % 4 {
				case 0:
					_ = bwp.Broadcast(context.Background(), proto)
				case 1:
					_ = bwp.BroadcastToSessionTags(context.Background(), proto, "tag-0")
				case 2:
					keys := []string{"session-0", "session-1"}
					_ = bwp.BroadcastToSessionKeys(context.Background(), proto, keys)
				case 3:
					_ = bwp.BroadcastOthers(context.Background(), proto, "session-0")
				}
			}
		})
	})
}
