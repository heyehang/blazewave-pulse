package blazewavepulse

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func mustRequest() *http.Request {
	req, _ := http.NewRequest("GET", "https://github.com/heyehang", nil)
	return req
}

// Mock connection for testing writeLoop functionality
type mockConnInterface struct {
	writeFunc     func(ctx context.Context, messageType int, data []byte) error
	readFunc      func() (messageType int, data []byte, err error)
	closeFunc     func() error
	remoteAddr    string
	localAddr     string
	writeHistory  []writeCall
	deadlineCalls atomic.Int32
	mu            sync.Mutex
}

type writeCall struct {
	ctx         context.Context
	messageType int
	data        []byte
}

func newMockConn() *mockConnInterface {
	return &mockConnInterface{
		remoteAddr:   "127.0.0.1:8080",
		localAddr:    "127.0.0.1:9090",
		writeHistory: make([]writeCall, 0),
	}
}

func (m *mockConnInterface) WriteFrame(ctx context.Context, frame []byte) error {
	payload, ok := serverFramePayload(frame)
	if !ok {
		return ErrProtoPackLen
	}
	return m.WriteMessage(ctx, MessageBinary, nil, payload)
}

func (m *mockConnInterface) WriteFrames(ctx context.Context, frames [][]byte) error {
	for _, frame := range frames {
		if err := m.WriteFrame(ctx, frame); err != nil {
			return err
		}
	}
	return nil
}

func (m *mockConnInterface) WriteMessage(ctx context.Context, messageType int, header []byte, body []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	// For testing, simulate the segmented write by combining header and body
	// In real implementation, this would be true zero-copy
	combined := make([]byte, len(header)+len(body))
	copy(combined, header)
	copy(combined[len(header):], body)

	if m.writeFunc != nil {
		err := m.writeFunc(ctx, messageType, combined)
		if err != nil {
			return err
		}
	}

	// Record the call
	m.writeHistory = append(m.writeHistory, writeCall{
		ctx:         ctx,
		messageType: messageType,
		data:        combined,
	})

	return nil
}

func (m *mockConnInterface) ReadMessage() (messageType int, data []byte, err error) {
	if m.readFunc != nil {
		return m.readFunc()
	}
	return 0, nil, nil
}

func (m *mockConnInterface) Close() error {
	if m.closeFunc != nil {
		return m.closeFunc()
	}
	return nil
}

func (m *mockConnInterface) SetWriteDeadline(t time.Time) error {
	m.deadlineCalls.Add(1)
	return nil
}

func (m *mockConnInterface) RemoteAddr() string {
	return m.remoteAddr
}

func (m *mockConnInterface) LocalAddr() string {
	return m.localAddr
}

func (m *mockConnInterface) GetWriteHistory() []writeCall {
	m.mu.Lock()
	defer m.mu.Unlock()
	result := make([]writeCall, len(m.writeHistory))
	copy(result, m.writeHistory)
	return result
}

// safeClose safely closes a session for testing (handles nil conn)
func safeClose(session *Session) {
	if session != nil {
		session.Close()
	}
}

// Helper function to create a mock session for testing
func createMockSessionForTest(key string, config *SessionConfig) *Session {
	if config == nil {
		config = DefaultConfig().SessionConfig
	}

	req, _ := http.NewRequest("GET", "https://github.com/heyehang", nil)

	return &Session{
		metaData:  make(map[string]any),
		tags:      make(map[string]struct{}),
		request:   req,
		createdAt: time.Now(),
		outbound:  NewRing(config.RingConfig.RingSize),
		key:       key,
		conn:      nil, // We'll test without actual connection for most tests
		done:      make(chan struct{}),
	}
}

// Helper function to create a session with mock connection for writeLoop testing
func createMockSessionWithConn(key string, conn ConnInterface, config *SessionConfig) *Session {
	if config == nil {
		config = DefaultConfig().SessionConfig
	}

	req, _ := http.NewRequest("GET", "https://github.com/heyehang", nil)

	return &Session{
		metaData:  make(map[string]any),
		tags:      make(map[string]struct{}),
		request:   req,
		createdAt: time.Now(),
		outbound:  NewRing(config.RingConfig.RingSize),
		key:       key,
		conn:      conn,
		done:      make(chan struct{}),
	}
}

func TestNewSessionWithConfigAndInterfaces(t *testing.T) {
	req, _ := http.NewRequest("GET", "https://github.com/heyehang/test", nil)
	tags := map[string]struct{}{
		"test": {},
		"vip":  {},
	}
	metaData := map[string]any{
		"user_id": 123,
		"role":    "admin",
	}
	config := DefaultConfig().SessionConfig
	mockConn := newMockConn()
	mockRing := NewRing(config.RingConfig.RingSize)

	// Test newSessionWithConfigAndInterfaces
	session := newSessionWithConfigAndInterfaces(mockConn, req, tags, metaData, config, mockRing, nil, nil)
	defer safeClose(session)

	// Verify basic fields
	if session.Request() != req {
		t.Error("Request not set correctly")
	}

	if session.outbound != mockRing {
		t.Error("Outbound ring not set correctly")
	}

	if session.conn != mockConn {
		t.Error("Connection not set correctly")
	}

	if session.done == nil {
		t.Error("Done channel not initialized")
	}

	if len(session.key) == 0 {
		t.Error("Session key not generated")
	}

	// Verify tags
	if !reflect.DeepEqual(session.Tags(), tags) {
		t.Errorf("Tags = %v, want %v", session.Tags(), tags)
	}

	// Verify metadata
	if session.metaData["user_id"] != 123 {
		t.Error("Metadata not set correctly")
	}

	// Verify CreatedAt is recent
	if time.Since(session.CreatedAt()) > time.Second {
		t.Error("CreatedAt not set to recent time")
	}
}

func TestNewSessionWithConfigAndInterfaces_NilInputs(t *testing.T) {
	req, _ := http.NewRequest("GET", "https://github.com/heyehang/test", nil)
	config := DefaultConfig().SessionConfig
	mockConn := newMockConn()
	mockRing := NewRing(config.RingConfig.RingSize)

	// Test with nil tags and metadata
	session := newSessionWithConfigAndInterfaces(mockConn, req, nil, nil, config, mockRing, nil, nil)
	defer safeClose(session)

	// Verify nil tags are handled
	if session.Tags() == nil {
		t.Error("Tags should be initialized to empty map when nil")
	}
	if len(session.Tags()) != 0 {
		t.Error("Tags should be empty when initialized from nil")
	}

	// Verify nil metadata is handled
	if session.metaData == nil {
		t.Error("MetaData should be initialized to empty map when nil")
	}
	if len(session.metaData) != 0 {
		t.Error("MetaData should be empty when initialized from nil")
	}
}

func TestNewSessionWithConfig(t *testing.T) {
	req, _ := http.NewRequest("GET", "https://github.com/heyehang/test", nil)
	tags := map[string]struct{}{
		"test": {},
	}
	metaData := map[string]any{
		"user_id": 123,
	}
	config := DefaultConfig().SessionConfig
	mockConn := newMockConn()

	// Test newSessionWithConfig (which calls newSessionWithConfigAndInterfaces)
	session := newSessionWithConfig(mockConn, req, tags, metaData, config, nil, nil)
	defer safeClose(session)

	// Verify basic functionality
	if session.Request() != req {
		t.Error("Request not set correctly")
	}

	if session.conn != mockConn {
		t.Error("Connection not set correctly")
	}

	if session.outbound == nil {
		t.Error("Outbound ring not initialized")
	}

	// Ring buffer automatically adjusts to next power of 2
	expectedCapacity := 8 // 7 -> 8 (next power of 2)
	if session.outbound.Capacity() != expectedCapacity {
		t.Errorf("Ring size = %d, want %d", session.outbound.Capacity(), expectedCapacity)
	}

	// Verify tags and metadata
	if !reflect.DeepEqual(session.Tags(), tags) {
		t.Errorf("Tags = %v, want %v", session.Tags(), tags)
	}

	if session.metaData["user_id"] != 123 {
		t.Error("Metadata not set correctly")
	}
}

func TestSession_NilInputsHandling(t *testing.T) {
	// Test session behavior with nil inputs
	req, _ := http.NewRequest("GET", "https://github.com/heyehang", nil)
	config := DefaultConfig().SessionConfig

	// Test with nil tags and metadata (simulating newSessionWithConfig behavior)
	var tags map[string]struct{}
	var metaData map[string]any

	// Simulate the nil handling logic from newSessionWithConfig
	if metaData == nil {
		metaData = make(map[string]any)
	}
	if tags == nil {
		tags = make(map[string]struct{})
	}

	session := &Session{
		metaData:  metaData,
		tags:      tags,
		request:   req,
		createdAt: time.Now(),
		outbound:  NewRing(config.RingConfig.RingSize),
		key:       generateSessionKey(),
		conn:      nil,
		done:      make(chan struct{}),
	}
	// Note: Skip defer session.Close() as it requires valid blazewave connection

	if session.Tags() == nil {
		t.Error("Tags should be initialized to empty map when nil")
	}

	if len(session.Tags()) != 0 {
		t.Error("Tags should be empty when initialized from nil")
	}

	if session.metaData == nil {
		t.Error("MetaData should be initialized to empty map when nil")
	}

	if len(session.metaData) != 0 {
		t.Error("MetaData should be empty when initialized from nil")
	}
}

// SendText method removed - only binary transmission supported now

func TestSession_SendBinary(t *testing.T) {
	tests := []struct {
		name      string
		version   int32
		operation int32
		sequence  int32
		body      []byte
	}{
		{
			name:      "Simple binary proto",
			version:   1,
			operation: 100,
			sequence:  1,
			body:      []byte{0x01, 0x02, 0x03, 0x04},
		},
		{
			name:      "Empty body",
			version:   2,
			operation: 200,
			sequence:  2,
			body:      nil,
		},
		{
			name:      "Large binary body",
			version:   3,
			operation: 300,
			sequence:  3,
			body:      make([]byte, 1000),
		},
		{
			name:      "Random binary data",
			version:   4,
			operation: 400,
			sequence:  4,
			body:      []byte{0xFF, 0x00, 0xAB, 0xCD, 0xEF, 0x12, 0x34, 0x56},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			session := createMockSessionForTest("test-session", nil)
			defer safeClose(session)

			ctx := context.Background()
			err := session.SendBinary(ctx, tt.version, tt.operation, tt.sequence, tt.body)

			if err != nil {
				t.Errorf("SendBinary() error = %v, want nil", err)
				return
			}

			frame, err := session.outbound.Peek(0)
			if err != nil {
				t.Errorf("Proto not added to outbound ring: %v", err)
				return
			}
			msg, err := decodeOutFrame(frame)
			if err != nil {
				t.Fatal(err)
			}

			if msg.Version != tt.version {
				t.Errorf("Proto Version = %v, want %v", msg.Version, tt.version)
			}
			if msg.Operation != tt.operation {
				t.Errorf("Proto Operation = %v, want %v", msg.Operation, tt.operation)
			}
			if msg.Sequence != tt.sequence {
				t.Errorf("Proto Sequence = %v, want %v", msg.Sequence, tt.sequence)
			}
			if !reflect.DeepEqual(msg.Body, tt.body) {
				t.Errorf("Proto Body = %v, want %v", msg.Body, tt.body)
			}
		})
	}
}

// SendText RingFull test removed - only binary transmission supported now

func TestSession_SendBinary_RingFull(t *testing.T) {
	session := createMockSessionForTest("test-session", nil)
	defer safeClose(session)

	ctx := context.Background()

	// Fill the ring buffer with binary messages
	ringSize := session.outbound.Capacity()
	for i := 0; i < ringSize; i++ {
		err := session.SendBinary(ctx, 1, 100, int32(i), []byte{0x01, 0x02})
		if err != nil {
			t.Errorf("SendBinary() #%d error = %v, want nil", i, err)
		}
	}

	// Try to send one more (should fail)
	err := session.SendBinary(ctx, 1, 100, int32(ringSize), []byte{0xFF})
	if err == nil {
		t.Error("SendBinary() should fail when ring is full")
	}
	if err != ErrRingFull {
		t.Errorf("SendBinary() error = %v, want %v", err, ErrRingFull)
	}
}

func TestSession_Set_Get(t *testing.T) {
	session := createMockSessionForTest("test-session", nil)
	defer safeClose(session)

	// Test setting and getting values
	testCases := []struct {
		key   string
		value any
	}{
		{"string_key", "string_value"},
		{"int_key", 42},
		{"bool_key", true},
		{"slice_key", []string{"a", "b", "c"}},
		{"map_key", map[string]int{"x": 1, "y": 2}},
		{"nil_key", nil},
	}

	for _, tc := range testCases {
		session.Set(tc.key, tc.value)

		value, exists := session.Get(tc.key)
		if !exists {
			t.Errorf("Get(%s) exists = false, want true", tc.key)
		}
		if !reflect.DeepEqual(value, tc.value) {
			t.Errorf("Get(%s) = %v, want %v", tc.key, value, tc.value)
		}
	}

	// Test getting non-existent key
	value, exists := session.Get("non_existent")
	if exists {
		t.Error("Get(non_existent) exists = true, want false")
	}
	if value != nil {
		t.Errorf("Get(non_existent) = %v, want nil", value)
	}
}

func TestSession_MustGet(t *testing.T) {
	session := createMockSessionForTest("test-session", nil)
	defer safeClose(session)

	// Test MustGet with existing key
	session.Set("existing_key", "test_value")
	value := session.MustGet("existing_key")
	if value != "test_value" {
		t.Errorf("MustGet(existing_key) = %v, want test_value", value)
	}

	// Test MustGet with non-existent key (should panic)
	defer func() {
		if r := recover(); r == nil {
			t.Error("MustGet should panic for non-existent key")
		} else {
			expectedMsg := "Key \"non_existent\" does not exist"
			if r != expectedMsg {
				t.Errorf("Panic proto = %v, want %v", r, expectedMsg)
			}
		}
	}()

	session.MustGet("non_existent")
}

func TestSession_UnSet(t *testing.T) {
	session := createMockSessionForTest("test-session", nil)
	defer safeClose(session)

	// Set some values
	session.Set("key1", "value1")
	session.Set("key2", "value2")

	// Verify they exist
	if _, exists := session.Get("key1"); !exists {
		t.Error("key1 should exist before UnSet")
	}
	if _, exists := session.Get("key2"); !exists {
		t.Error("key2 should exist before UnSet")
	}

	// UnSet key1
	session.UnSet("key1")

	// Verify key1 is gone, key2 still exists
	if _, exists := session.Get("key1"); exists {
		t.Error("key1 should not exist after UnSet")
	}
	if _, exists := session.Get("key2"); !exists {
		t.Error("key2 should still exist after UnSet of key1")
	}

	// UnSet non-existent key (should not panic)
	session.UnSet("non_existent")
}

func TestSession_Close(t *testing.T) {
	session := createMockSessionForTest("test-session", nil)

	// Use safe close for testing (since we don't have real blazewave connection)
	safeClose(session)

	// Verify done channel is closed
	select {
	case <-session.done:
		// Expected - channel should be closed
	default:
		t.Error("Done channel should be closed after Close()")
	}
}

func TestSession_ConcurrentAccess(t *testing.T) {
	session := createMockSessionForTest("test-session", nil)
	defer safeClose(session)

	const numGoroutines = 100
	const numOperations = 1000

	var wg sync.WaitGroup

	// Concurrent Set operations
	wg.Add(numGoroutines)
	for i := 0; i < numGoroutines; i++ {
		go func(id int) {
			defer wg.Done()
			for j := 0; j < numOperations; j++ {
				key := string(rune('a'+(id%26))) + string(rune('0'+(j%10)))
				value := id*numOperations + j
				session.Set(key, value)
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
				session.Get(key)
			}
		}(i)
	}

	// Concurrent UnSet operations
	wg.Add(numGoroutines)
	for i := 0; i < numGoroutines; i++ {
		go func(id int) {
			defer wg.Done()
			for j := 0; j < numOperations/10; j++ {
				key := string(rune('a'+(id%26))) + string(rune('0'+(j%10)))
				session.UnSet(key)
			}
		}(i)
	}

	wg.Wait()

	// Test should complete without race conditions or panics
}

func TestSession_writeLoopWithConfig(t *testing.T) {
	t.Run("Normal operation", func(t *testing.T) {
		mockConn := newMockConn()
		config := DefaultConfig().SessionConfig
		session := newSessionWithConfig(mockConn, mustRequest(), nil, nil, config, nil, nil)
		defer session.Close()

		ctx := context.Background()
		session.SendBinary(ctx, 1, 100, 1, []byte("test proto 1"))
		session.SendBinary(ctx, 2, 200, 2, []byte{0x01, 0x02})

		done := make(chan struct{})
		go func() {
			defer close(done)
			time.Sleep(50 * time.Millisecond)
			session.Close()
		}()

		// Wait for completion
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Fatal("writeLoop test timed out")
		}

		// Verify messages were written
		history := mockConn.GetWriteHistory()
		if len(history) < 2 {
			t.Errorf("Expected at least 2 messages written, got %d", len(history))
		}
	})

	t.Run("Connection write error", func(t *testing.T) {
		mockConn := newMockConn()
		mockConn.writeFunc = func(ctx context.Context, messageType int, data []byte) error {
			return errors.New("connection write error")
		}

		config := DefaultConfig().SessionConfig
		session := newSessionWithConfig(mockConn, mustRequest(), nil, nil, config, nil, nil)

		ctx := context.Background()
		session.SendBinary(ctx, 1, 100, 1, []byte("test proto"))

		done := make(chan struct{})
		go func() {
			defer close(done)
			time.Sleep(50 * time.Millisecond)
			session.Close()
		}()

		// Wait for completion
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Fatal("writeLoop test timed out")
		}

		// Verify that despite the error, the writeLoop handled it gracefully
		// (continued running and advanced the ring buffer)
	})

	t.Run("Empty ring buffer", func(t *testing.T) {
		mockConn := newMockConn()
		config := DefaultConfig().SessionConfig
		// Use very short sleep duration for faster test
		config.WriteLoopSleepDuration = 1 * time.Millisecond
		session := newSessionWithConfig(mockConn, mustRequest(), nil, nil, config, nil, nil)

		done := make(chan struct{})
		go func() {
			defer close(done)
			time.Sleep(20 * time.Millisecond)
			session.Close()
		}()

		// Wait for completion
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Fatal("writeLoop test timed out")
		}

		// Verify no messages were written (ring was empty)
		history := mockConn.GetWriteHistory()
		if len(history) != 0 {
			t.Errorf("Expected 0 messages written, got %d", len(history))
		}
	})

	t.Run("Session close during operation", func(t *testing.T) {
		mockConn := newMockConn()
		config := DefaultConfig().SessionConfig
		session := newSessionWithConfig(mockConn, mustRequest(), nil, nil, config, nil, nil)

		done := make(chan struct{})
		go func() {
			defer close(done)

			ctx := context.Background()
			for i := 0; i < 5; i++ {
				session.SendBinary(ctx, 1, 100, int32(i), []byte("test"))
				time.Sleep(5 * time.Millisecond)
			}

			// Close during operation
			session.Close()
		}()

		// Wait for completion
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Fatal("writeLoop test timed out")
		}

		// The test passes if writeLoop terminates properly when session is closed
	})
}

func TestSession_InterfaceCompliance(t *testing.T) {
	// Verify that Session implements SessionInterface
	session := createMockSessionForTest("test-session", nil)
	defer safeClose(session)

	// Test that session can be assigned to SessionInterface
	var _ SessionInterface = session

	// Test all interface methods are callable
	ctx := context.Background()

	// Test SendBinary
	err := session.SendBinary(ctx, 1, 100, 1, []byte("test"))
	if err != nil {
		t.Errorf("SendBinary() error = %v", err)
	}

	// Test SendBinary with different data
	err = session.SendBinary(ctx, 2, 200, 2, []byte{0x01})
	if err != nil {
		t.Errorf("SendBinary() error = %v", err)
	}

	// Test metadata operations
	session.Set("test_key", "test_value")
	value, exists := session.Get("test_key")
	if !exists || value != "test_value" {
		t.Error("Set/Get not working correctly")
	}

	mustValue := session.MustGet("test_key")
	if mustValue != "test_value" {
		t.Error("MustGet not working correctly")
	}

	session.UnSet("test_key")
	_, exists = session.Get("test_key")
	if exists {
		t.Error("UnSet not working correctly")
	}

	// Test read-only properties
	if session.Key() == "" {
		t.Error("Key() should return non-empty string")
	}

	if session.Tags() == nil {
		t.Error("Tags() should return non-nil map")
	}

	if session.Request() == nil {
		t.Error("Request() should return non-nil request")
	}

	if session.CreatedAt().IsZero() {
		t.Error("CreatedAt() should return non-zero time")
	}

	// Test Close (should not panic)
	// Note: Using safeClose since this session doesn't have a real connection
	safeClose(session)
}

func TestSession_ErrorHandling(t *testing.T) {
	// SendText with full ring buffer test removed - only binary transmission supported now

	t.Run("SendBinary with full ring buffer", func(t *testing.T) {
		session := createMockSessionForTest("test-session", nil)
		defer safeClose(session)

		ctx := context.Background()
		ringSize := session.outbound.Capacity()

		// Fill the ring buffer
		for i := 0; i < ringSize; i++ {
			err := session.SendBinary(ctx, 1, 100, int32(i), []byte{0x01})
			if err != nil {
				t.Errorf("SendBinary() #%d error = %v, want nil", i, err)
			}
		}

		// Try to send one more (should fail)
		err := session.SendBinary(ctx, 1, 100, int32(ringSize), []byte{0xFF})
		if err != ErrRingFull {
			t.Errorf("SendBinary() error = %v, want %v", err, ErrRingFull)
		}
	})

	t.Run("Connection errors in writeLoop", func(t *testing.T) {
		writeErrors := 0
		mockConn := newMockConn()
		mockConn.writeFunc = func(ctx context.Context, messageType int, data []byte) error {
			writeErrors++
			if writeErrors <= 2 { // First two writes fail
				return errors.New("connection error")
			}
			return nil // Third write succeeds
		}

		config := DefaultConfig().SessionConfig
		config.WriteLoopSleepDuration = 1 * time.Millisecond
		session := newSessionWithConfig(mockConn, mustRequest(), nil, nil, config, nil, nil)

		ctx := context.Background()
		session.SendBinary(ctx, 1, 100, 1, []byte("message1"))
		session.SendBinary(ctx, 1, 100, 2, []byte("message2"))
		session.SendBinary(ctx, 1, 100, 3, []byte("message3"))

		done := make(chan struct{})
		go func() {
			defer close(done)
			time.Sleep(50 * time.Millisecond)
			session.Close()
		}()

		// Wait for completion
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Fatal("writeLoop test timed out")
		}

		// A write failure closes the session instead of skipping to the next message.
		select {
		case <-session.done:
		default:
			t.Fatal("write error should close the session")
		}
		if writeErrors != 1 {
			t.Errorf("write attempts = %d, want 1", writeErrors)
		}
	})

	t.Run("Close connection error", func(t *testing.T) {
		closeCallCount := 0
		mockConn := newMockConn()
		mockConn.closeFunc = func() error {
			closeCallCount++
			return errors.New("close error")
		}

		session := createMockSessionWithConn("test-session", mockConn, nil)

		// Close should handle connection close errors gracefully
		session.Close()

		// Verify close was called
		if closeCallCount != 1 {
			t.Errorf("Expected 1 close call, got %d", closeCallCount)
		}

		// Verify done channel is closed despite close error
		select {
		case <-session.done:
			// Expected - channel should be closed
		default:
			t.Error("Done channel should be closed even if conn.Close() fails")
		}
	})

	t.Run("Multiple Close calls", func(t *testing.T) {
		session := createMockSessionForTest("test-session", nil)

		// Multiple close calls should be safe
		session.Close()
		session.Close()
		session.Close()

		// Verify done channel state
		select {
		case <-session.done:
			// Expected - channel should be closed
		default:
			t.Error("Done channel should be closed")
		}
	})
}

func TestSession_ConcurrentWriteLoop(t *testing.T) {
	t.Run("Concurrent Send and writeLoop", func(t *testing.T) {
		mockConn := newMockConn()
		config := DefaultConfig().SessionConfig
		config.WriteLoopSleepDuration = 1 * time.Millisecond
		session := newSessionWithConfig(mockConn, mustRequest(), nil, nil, config, nil, nil)

		const numMessages = 100
		const numSenders = 10

		var wg sync.WaitGroup
		ctx := context.Background()

		// Start multiple goroutines sending messages
		for i := 0; i < numSenders; i++ {
			wg.Add(1)
			go func(senderID int) {
				defer wg.Done()
				for j := 0; j < numMessages/numSenders; j++ {
					proto := []byte("sender " + string(rune('0'+senderID)) + " proto " + string(rune('0'+j)))

					// Send binary messages
					session.SendBinary(ctx, 1, 100, int32(senderID*1000+j), proto)

					// Small delay to allow writeLoop to process
					time.Sleep(time.Microsecond)
				}
			}(i)
		}

		// Wait for all sends to complete
		wg.Wait()

		// Give writeLoop time to process all messages
		time.Sleep(100 * time.Millisecond)

		// Close session
		session.Close()

		// Verify messages were processed
		history := mockConn.GetWriteHistory()
		t.Logf("Processed %d messages", len(history))

		// We should have processed at least some messages
		// (might not be all due to ring buffer overflow)
		if len(history) == 0 {
			t.Error("Expected some messages to be processed")
		}
	})

	t.Run("Concurrent Send with ring buffer contention", func(t *testing.T) {
		// Use a small ring buffer to force contention
		config := DefaultConfig().SessionConfig
		config.RingConfig.RingSize = 2 // Very small ring

		mockConn := newMockConn()
		session := newSessionWithConfigAndInterfaces(mockConn, mustRequest(), nil, nil, config, NewRing(2), nil, nil)
		// Stall the conn so the worker holds at most one batch and the ring fills.
		mockConn.mu.Lock()

		const numSenders = 5
		const numMessages = 10
		successCount := int64(0)
		errorCount := int64(0)

		var wg sync.WaitGroup
		ctx := context.Background()

		// Start multiple goroutines trying to send messages
		for i := 0; i < numSenders; i++ {
			wg.Add(1)
			go func(senderID int) {
				defer wg.Done()
				for j := 0; j < numMessages; j++ {
					err := session.SendBinary(ctx, 1, 100, int32(senderID*100+j), []byte("test"))
					if err == nil {
						atomic.AddInt64(&successCount, 1)
					} else if err == ErrRingFull {
						atomic.AddInt64(&errorCount, 1)
					}
					time.Sleep(time.Millisecond)
				}
			}(i)
		}

		wg.Wait()
		mockConn.mu.Unlock()

		// Close session
		time.Sleep(50 * time.Millisecond)
		session.Close()

		totalAttempts := int64(numSenders * numMessages)
		totalResults := atomic.LoadInt64(&successCount) + atomic.LoadInt64(&errorCount)

		t.Logf("Success: %d, Errors: %d, Total: %d", successCount, errorCount, totalResults)

		if totalResults != totalAttempts {
			t.Errorf("Expected %d total results, got %d", totalAttempts, totalResults)
		}

		// Should have some successful sends and some ring full errors
		if atomic.LoadInt64(&successCount) == 0 {
			t.Error("Expected some successful sends")
		}
		if atomic.LoadInt64(&errorCount) == 0 {
			t.Error("Expected some ring full errors due to contention")
		}
	})

	t.Run("writeLoop stress test", func(t *testing.T) {
		mockConn := newMockConn()
		config := DefaultConfig().SessionConfig
		config.WriteLoopSleepDuration = 100 * time.Nanosecond // Very fast processing
		session := newSessionWithConfig(mockConn, mustRequest(), nil, nil, config, nil, nil)

		const duration = 50 * time.Millisecond
		messagesAdded := int64(0)

		ctx := context.Background()
		startTime := time.Now()

		// Continuously add messages for a short duration
		go func() {
			for time.Since(startTime) < duration {
				if session.SendBinary(ctx, 1, 100, int32(atomic.LoadInt64(&messagesAdded)), []byte("stress test")) == nil {
					atomic.AddInt64(&messagesAdded, 1)
				}
			}
		}()

		// Wait for stress test duration
		time.Sleep(duration)

		// Give writeLoop time to process remaining messages
		time.Sleep(20 * time.Millisecond)

		// Close session
		session.Close()

		totalAdded := atomic.LoadInt64(&messagesAdded)
		history := mockConn.GetWriteHistory()

		t.Logf("Added %d messages, processed %d messages", totalAdded, len(history))

		// Verify writeLoop handled the stress
		if len(history) == 0 && totalAdded > 0 {
			t.Error("writeLoop should have processed some messages")
		}
	})
}

func TestSession_MetaDataRace(t *testing.T) {
	session := createMockSessionForTest("test-session", nil)
	defer safeClose(session)

	// Test for race conditions in metadata access
	done := make(chan struct{})

	// Writer goroutine
	go func() {
		for i := 0; i < 1000; i++ {
			session.Set("counter", i)
			time.Sleep(time.Microsecond)
		}
		close(done)
	}()

	// Reader goroutine
	go func() {
		for {
			select {
			case <-done:
				return
			default:
				session.Get("counter")
				time.Sleep(time.Microsecond)
			}
		}
	}()

	// Unset goroutine
	go func() {
		for {
			select {
			case <-done:
				return
			default:
				session.UnSet("counter")
				time.Sleep(10 * time.Microsecond)
			}
		}
	}()

	// Wait for completion
	<-done
	time.Sleep(10 * time.Millisecond)
}

func TestSession_EdgeCases(t *testing.T) {
	t.Run("Set with nil metadata", func(t *testing.T) {
		session := createMockSessionForTest("test-session", nil)
		defer safeClose(session)

		// Manually set metaData to nil
		session.metaData = nil

		// Set should initialize metaData
		session.Set("test_key", "test_value")

		if session.metaData == nil {
			t.Error("metaData should be initialized by Set")
		}

		value, exists := session.Get("test_key")
		if !exists || value != "test_value" {
			t.Error("Value should be set correctly even when metaData was nil")
		}
	})

	t.Run("Get with nil metadata", func(t *testing.T) {
		session := createMockSessionForTest("test-session", nil)
		defer safeClose(session)

		// Manually set metaData to nil
		session.metaData = nil

		// Get should handle nil metaData gracefully
		value, exists := session.Get("any_key")
		if exists || value != nil {
			t.Error("Get should return (nil, false) when metaData is nil")
		}
	})

	t.Run("UnSet with nil metadata", func(t *testing.T) {
		session := createMockSessionForTest("test-session", nil)
		defer safeClose(session)

		// Manually set metaData to nil
		session.metaData = nil

		// UnSet should handle nil metaData gracefully (not panic)
		session.UnSet("any_key")
	})
}

// Benchmark tests
func BenchmarkSession_Set(b *testing.B) {
	session := createMockSessionForTest("test-session", nil)
	defer safeClose(session)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		key := string(rune('a' + (i % 26)))
		session.Set(key, i)
	}
}

func BenchmarkSession_Get(b *testing.B) {
	session := createMockSessionForTest("test-session", nil)
	defer safeClose(session)

	// Pre-populate with some data
	for i := 0; i < 1000; i++ {
		key := string(rune('a' + (i % 26)))
		session.Set(key, i)
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		key := string(rune('a' + (i % 26)))
		session.Get(key)
	}
}

// SendText benchmark removed - only binary transmission supported now

func BenchmarkSession_SendBinary(b *testing.B) {
	session := createMockSessionForTest("test-session", nil)
	defer safeClose(session)

	ctx := context.Background()
	body := []byte{0x01, 0x02, 0x03, 0x04}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		// Reset ring to avoid overflow
		if i%100 == 0 {
			session.outbound.Reset()
		}
		session.SendBinary(ctx, 1, 100, int32(i), body)
	}
}

func BenchmarkSession_ConcurrentSetGet(b *testing.B) {
	session := createMockSessionForTest("test-session", nil)
	defer safeClose(session)

	b.RunParallel(func(pb *testing.PB) {
		i := 0
		for pb.Next() {
			key := string(rune('a' + (i % 26)))
			if i%2 == 0 {
				session.Set(key, i)
			} else {
				session.Get(key)
			}
			i++
		}
	})
}
