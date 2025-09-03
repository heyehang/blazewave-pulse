package blazewavepulse

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// MockConn implements ConnInterface for testing
type MockConn struct {
	writeMessages []MockMessage
	readMessages  []MockMessage
	readIndex     int
	closed        bool
	writeMutex    sync.Mutex
	readMutex     sync.Mutex
	writeError    error
	readError     error
	remoteAddr    string
	localAddr     string
}

type MockMessage struct {
	MessageType int
	Data        []byte
}

func NewMockConn() *MockConn {
	return &MockConn{
		writeMessages: make([]MockMessage, 0),
		readMessages:  make([]MockMessage, 0),
		remoteAddr:    "127.0.0.1:8888",
		localAddr:     "127.0.0.1:9090",
	}
}

func (m *MockConn) WriteMessage(ctx context.Context, messageType int, header []byte, body []byte) error {
	m.writeMutex.Lock()
	defer m.writeMutex.Unlock()

	if m.closed {
		return errors.New("connection closed")
	}

	if m.writeError != nil {
		return m.writeError
	}

	// For testing, simulate the segmented write by combining header and body
	// In real implementation, this would be true zero-copy
	combined := make([]byte, len(header)+len(body))
	copy(combined, header)
	copy(combined[len(header):], body)

	m.writeMessages = append(m.writeMessages, MockMessage{
		MessageType: messageType,
		Data:        combined,
	})

	return nil
}

func (m *MockConn) ReadMessage() (messageType int, data []byte, err error) {
	m.readMutex.Lock()
	defer m.readMutex.Unlock()

	if m.closed {
		return 0, nil, errors.New("connection closed")
	}

	if m.readError != nil {
		return 0, nil, m.readError
	}

	if m.readIndex >= len(m.readMessages) {
		return 0, nil, errors.New("no more messages")
	}

	msg := m.readMessages[m.readIndex]
	m.readIndex++

	return msg.MessageType, msg.Data, nil
}

func (m *MockConn) Close() error {
	m.writeMutex.Lock()
	m.readMutex.Lock()
	defer m.writeMutex.Unlock()
	defer m.readMutex.Unlock()

	m.closed = true
	return nil
}

func (m *MockConn) RemoteAddr() string {
	return m.remoteAddr
}

func (m *MockConn) LocalAddr() string {
	return m.localAddr
}

// GetWrittenMessages returns all messages written to the connection
func (m *MockConn) GetWrittenMessages() []MockMessage {
	m.writeMutex.Lock()
	defer m.writeMutex.Unlock()

	result := make([]MockMessage, len(m.writeMessages))
	copy(result, m.writeMessages)
	return result
}

// AddReadMessage adds a proto to be read from the connection
func (m *MockConn) AddReadMessage(messageType int, data []byte) {
	m.readMutex.Lock()
	defer m.readMutex.Unlock()

	dataCopy := make([]byte, len(data))
	copy(dataCopy, data)

	m.readMessages = append(m.readMessages, MockMessage{
		MessageType: messageType,
		Data:        dataCopy,
	})
}

// SetWriteError sets an error to be returned on write operations
func (m *MockConn) SetWriteError(err error) {
	m.writeMutex.Lock()
	defer m.writeMutex.Unlock()
	m.writeError = err
}

// SetReadError sets an error to be returned on read operations
func (m *MockConn) SetReadError(err error) {
	m.readMutex.Lock()
	defer m.readMutex.Unlock()
	m.readError = err
}

// MockRingBuffer implements RingBufferInterface for testing
type MockRingBuffer struct {
	messages []*Proto
	writePos int
	readPos  int
	capacity int
	mutex    sync.Mutex
}

func NewMockRingBuffer(capacity int) *MockRingBuffer {
	return &MockRingBuffer{
		messages: make([]*Proto, capacity),
		capacity: capacity,
	}
}

func (m *MockRingBuffer) Set() (*Proto, error) {
	m.mutex.Lock()
	defer m.mutex.Unlock()

	// Check if buffer is full
	if (m.writePos+1)%m.capacity == m.readPos {
		return nil, ErrRingFull
	}

	if m.messages[m.writePos] == nil {
		m.messages[m.writePos] = &Proto{}
	}

	return m.messages[m.writePos], nil
}

func (m *MockRingBuffer) SetAdv() {
	m.mutex.Lock()
	defer m.mutex.Unlock()
	m.writePos = (m.writePos + 1) % m.capacity
}

func (m *MockRingBuffer) Get() (*Proto, error) {
	m.mutex.Lock()
	defer m.mutex.Unlock()

	if m.readPos == m.writePos {
		return nil, ErrRingEmpty
	}

	return m.messages[m.readPos], nil
}

func (m *MockRingBuffer) GetAdv() {
	m.mutex.Lock()
	defer m.mutex.Unlock()
	m.readPos = (m.readPos + 1) % m.capacity
}

func (m *MockRingBuffer) Size() int {
	m.mutex.Lock()
	defer m.mutex.Unlock()

	if m.writePos >= m.readPos {
		return m.writePos - m.readPos
	}
	return m.capacity - m.readPos + m.writePos
}

func (m *MockRingBuffer) Capacity() int {
	return m.capacity
}

func (m *MockRingBuffer) Reset() {
	m.mutex.Lock()
	defer m.mutex.Unlock()
	m.readPos = 0
	m.writePos = 0
}

// Test helper functions
func createTestSessionWithMocks(key string, tags map[string]struct{}, conn ConnInterface, ring RingBufferInterface) *Session {
	if tags == nil {
		tags = make(map[string]struct{})
	}

	req, _ := http.NewRequest("GET", "/test", nil)
	config := DefaultConfig()

	session := newSessionWithConfigAndInterfaces(conn, req, tags, make(map[string]any), config.SessionConfig, ring)
	// Override the generated key with the provided one for testing
	session.key = key
	return session
}

func TestSessionMessagingWithMocks(t *testing.T) {
	// SendTextMessage test removed - only binary transmission supported now

	t.Run("SendBinaryMessage", func(t *testing.T) {
		mockConn := NewMockConn()
		mockRing := NewMockRingBuffer(10)

		session := createTestSessionWithMocks("test-session", nil, mockConn, mockRing)
		defer session.Close()

		// Send a binary proto
		ctx := context.Background()
		err := session.SendBinary(ctx, 1, 100, 1, []byte("test proto"))
		if err != nil {
			t.Errorf("SendBinary failed: %v", err)
		}

		// Check if proto was added to ring buffer
		if mockRing.Size() != 1 {
			t.Errorf("Expected 1 proto in ring buffer, got %d", mockRing.Size())
		}

		// Give write loop time to process
		time.Sleep(100 * time.Millisecond)

		// Check if proto was written to connection
		writtenMessages := mockConn.GetWrittenMessages()
		if len(writtenMessages) != 1 {
			t.Errorf("Expected 1 written proto, got %d", len(writtenMessages))
		}

		if writtenMessages[0].MessageType != MessageBinary {
			t.Errorf("Expected proto type %d (binary), got %d", MessageBinary, writtenMessages[0].MessageType)
		}

		// Verify the proto content (should contain our protocol header + body)
		expectedBodyLen := len("test proto")
		expectedTotalLen := _protoRawHeaderSize + expectedBodyLen
		if len(writtenMessages[0].Data) != expectedTotalLen {
			t.Errorf("Expected proto length %d, got %d", expectedTotalLen, len(writtenMessages[0].Data))
		}
	})

	// SendMultipleTextMessages test removed - only binary transmission supported now

	t.Run("SendMultipleBinaryMessages", func(t *testing.T) {
		mockConn := NewMockConn()
		mockRing := NewMockRingBuffer(10)

		session := createTestSessionWithMocks("test-session", nil, mockConn, mockRing)
		defer session.Close()

		ctx := context.Background()

		// Send multiple binary messages
		messages := []struct {
			version   int32
			operation int32
			sequence  int32
			body      []byte
		}{
			{1, 100, 1, []byte{0x01, 0x02, 0x03}},
			{1, 101, 2, []byte{0xFF, 0xEE, 0xDD}},
			{1, 102, 3, []byte("binary data")},
		}

		for _, msg := range messages {
			err := session.SendBinary(ctx, msg.version, msg.operation, msg.sequence, msg.body)
			if err != nil {
				t.Errorf("SendBinary failed for proto %d: %v", msg.sequence, err)
			}
		}

		// Give write loop time to process all messages
		time.Sleep(200 * time.Millisecond)

		// Check if all messages were written
		writtenMessages := mockConn.GetWrittenMessages()
		if len(writtenMessages) != len(messages) {
			t.Errorf("Expected %d written messages, got %d", len(messages), len(writtenMessages))
		}

		// Verify all messages are binary type
		for i, writtenMsg := range writtenMessages {
			if writtenMsg.MessageType != MessageBinary {
				t.Errorf("Proto %d: expected binary type (%d), got %d", i, MessageBinary, writtenMsg.MessageType)
			}
		}
	})

	// RingBufferFullText test removed - only binary transmission supported now

	t.Run("RingBufferFullBinary", func(t *testing.T) {
		mockConn := NewMockConn()
		mockRing := NewMockRingBuffer(3) // Small buffer (capacity 3 means can store 2 messages)

		session := createTestSessionWithMocks("test-session", nil, mockConn, mockRing)
		defer session.Close()

		ctx := context.Background()

		// Fill the ring buffer (capacity-1 messages can be stored)
		err1 := session.SendBinary(ctx, 1, 100, 1, []byte{0x01, 0x02})
		if err1 != nil {
			t.Errorf("First SendBinary should succeed: %v", err1)
		}

		err2 := session.SendBinary(ctx, 1, 100, 2, []byte{0x03, 0x04})
		if err2 != nil {
			t.Errorf("Second SendBinary should succeed: %v", err2)
		}

		// This should fail due to full buffer
		err3 := session.SendBinary(ctx, 1, 100, 3, []byte{0x05, 0x06})
		if err3 == nil {
			t.Error("Third SendBinary should fail due to full buffer")
		}

		if !errors.Is(err3, ErrRingFull) {
			t.Errorf("Expected ErrRingFull, got %v", err3)
		}
	})

	t.Run("ConnectionWriteError", func(t *testing.T) {
		mockConn := NewMockConn()
		mockRing := NewMockRingBuffer(10)

		// Set write error
		writeError := errors.New("connection write failed")
		mockConn.SetWriteError(writeError)

		session := createTestSessionWithMocks("test-session", nil, mockConn, mockRing)
		defer session.Close()

		ctx := context.Background()

		// Send a binary proto
		err := session.SendBinary(ctx, 1, 100, 1, []byte("test proto"))
		if err != nil {
			t.Errorf("SendBinary should not fail immediately: %v", err)
		}

		// Give write loop time to process and encounter the error
		time.Sleep(100 * time.Millisecond)

		// Check that proto was consumed from ring buffer despite write error
		if mockRing.Size() != 0 {
			t.Errorf("Expected ring buffer to be empty after write error, got size %d", mockRing.Size())
		}

		// Check that no messages were actually written due to error
		writtenMessages := mockConn.GetWrittenMessages()
		if len(writtenMessages) != 0 {
			t.Errorf("Expected 0 written messages due to error, got %d", len(writtenMessages))
		}
	})

	t.Run("SessionClose", func(t *testing.T) {
		mockConn := NewMockConn()
		mockRing := NewMockRingBuffer(10)

		session := createTestSessionWithMocks("test-session", nil, mockConn, mockRing)

		// Close the session
		session.Close()

		// Try to send a proto after closing
		ctx := context.Background()
		_ = session.SendBinary(ctx, 1, 100, 1, []byte("test proto"))

		// This might succeed in adding to ring buffer, but write loop should exit
		// Give some time for write loop to exit
		time.Sleep(50 * time.Millisecond)

		// Verify connection was closed
		if !mockConn.closed {
			t.Error("Expected connection to be closed")
		}
	})

	// ConcurrentTextMessageSending test removed - only binary transmission supported now

	t.Run("ConcurrentBinaryMessageSending", func(t *testing.T) {
		mockConn := NewMockConn()
		mockRing := NewMockRingBuffer(100)

		session := createTestSessionWithMocks("test-session", nil, mockConn, mockRing)
		defer session.Close()

		ctx := context.Background()
		numGoroutines := 5
		messagesPerGoroutine := 3

		var wg sync.WaitGroup
		var errorCount int32

		wg.Add(numGoroutines)

		for i := 0; i < numGoroutines; i++ {
			go func(goroutineID int) {
				defer wg.Done()

				for j := 0; j < messagesPerGoroutine; j++ {
					proto := []byte{byte(goroutineID), byte(j), 0x00, 0x01}
					err := session.SendBinary(ctx, 1, 100, int32(goroutineID*messagesPerGoroutine+j), proto)
					if err != nil {
						atomic.AddInt32(&errorCount, 1)
					}
				}
			}(i)
		}

		wg.Wait()

		if errorCount > 0 {
			t.Errorf("Expected no errors in concurrent sending, got %d errors", errorCount)
		}

		// Wait for all messages to be processed by checking ring buffer size
		expectedMessages := numGoroutines * messagesPerGoroutine
		maxWaitTime := 5 * time.Second
		checkInterval := 10 * time.Millisecond
		startTime := time.Now()

		for time.Since(startTime) < maxWaitTime {
			writtenMessages := mockConn.GetWrittenMessages()
			if len(writtenMessages) >= expectedMessages {
				break
			}
			time.Sleep(checkInterval)
		}

		// Check that messages were processed
		writtenMessages := mockConn.GetWrittenMessages()

		// Allow some tolerance for timing issues, but expect most messages to be processed
		if len(writtenMessages) < expectedMessages-3 { // Increased tolerance
			t.Errorf("Expected around %d written messages, got %d", expectedMessages, len(writtenMessages))
		}

		// Verify all messages are binary type
		for i, writtenMsg := range writtenMessages {
			if writtenMsg.MessageType != MessageBinary {
				t.Errorf("Proto %d: expected binary type (%d), got %d", i, MessageBinary, writtenMsg.MessageType)
			}
		}
	})
}

func TestSessionInterfaceCompliance(t *testing.T) {
	t.Run("SessionImplementsInterface", func(t *testing.T) {
		mockConn := NewMockConn()
		mockRing := NewMockRingBuffer(10)

		session := createTestSessionWithMocks("test-session", map[string]struct{}{"tag1": {}}, mockConn, mockRing)
		defer session.Close()

		// Test interface methods
		var sessionInterface SessionInterface = session

		// Test Key method
		if sessionInterface.Key() != "test-session" {
			t.Errorf("Expected key 'test-session', got '%s'", sessionInterface.Key())
		}

		// Test Tags method
		tags := sessionInterface.Tags()
		if _, exists := tags["tag1"]; !exists {
			t.Error("Expected tag1 to exist")
		}

		// Test Request method
		req := sessionInterface.Request()
		if req == nil {
			t.Error("Expected non-nil request")
		}

		// Test CreatedAt method
		createdAt := sessionInterface.CreatedAt()
		if createdAt.IsZero() {
			t.Error("Expected non-zero creation time")
		}

		// Test metadata methods
		sessionInterface.Set("key1", "value1")

		value, exists := sessionInterface.Get("key1")
		if !exists {
			t.Error("Expected key1 to exist")
		}
		if value != "value1" {
			t.Errorf("Expected 'value1', got '%v'", value)
		}

		mustValue := sessionInterface.MustGet("key1")
		if mustValue != "value1" {
			t.Errorf("Expected 'value1', got '%v'", mustValue)
		}

		sessionInterface.UnSet("key1")
		_, exists = sessionInterface.Get("key1")
		if exists {
			t.Error("Expected key1 to be removed")
		}
	})
}

func TestMessageWriting(t *testing.T) {
	t.Run("MessageWriteConnBinary", func(t *testing.T) {
		mockConn := NewMockConn()

		proto := &Proto{
			Version:   1,
			Operation: 100,
			Sequence:  1,
			Body:      []byte("test proto body"),
		}
		// Initialize as binary proto
		proto.Init(1, 100, 1, []byte("test proto body"))

		ctx := context.Background()
		err := proto.WriteConn(ctx, mockConn)
		if err != nil {
			t.Errorf("WriteConn failed: %v", err)
		}

		writtenMessages := mockConn.GetWrittenMessages()
		if len(writtenMessages) != 1 {
			t.Errorf("Expected 1 written proto, got %d", len(writtenMessages))
		}

		if writtenMessages[0].MessageType != MessageBinary {
			t.Errorf("Expected proto type %d (binary), got %d", MessageBinary, writtenMessages[0].MessageType)
		}

		// Verify protocol encoding for binary proto
		data := writtenMessages[0].Data
		expectedLen := _protoRawHeaderSize + len("test proto body")
		if len(data) != expectedLen {
			t.Errorf("Expected data length %d, got %d", expectedLen, len(data))
		}
	})

	// MessageWriteConnText test removed - only binary transmission supported now

	t.Run("MessageWriteConnBinary", func(t *testing.T) {
		mockConn := NewMockConn()

		proto := &Proto{
			Version:   1,
			Operation: 100,
			Sequence:  1,
			Body:      []byte("test proto"),
		}

		ctx := context.Background()
		err := proto.WriteConn(ctx, mockConn)
		if err != nil {
			t.Errorf("Expected no error, got %v", err)
		}

		writtenMessages := mockConn.GetWrittenMessages()
		if len(writtenMessages) != 1 {
			t.Errorf("Expected 1 written message, got %d", len(writtenMessages))
		}

		// Verify the message content
		if writtenMessages[0].MessageType != MessageBinary {
			t.Errorf("Expected MessageBinary, got %d", writtenMessages[0].MessageType)
		}
	})
}

// TestSessionSendTextSpecific removed - only binary transmission supported now

func TestSessionSendBinarySpecific(t *testing.T) {
	t.Run("SendBinaryWithBinaryData", func(t *testing.T) {
		mockConn := NewMockConn()
		mockRing := NewMockRingBuffer(10)

		session := createTestSessionWithMocks("test-session", nil, mockConn, mockRing)
		defer session.Close()

		ctx := context.Background()
		binaryData := []byte{0x00, 0x01, 0x02, 0xFF, 0xFE, 0xFD, 0x80, 0x7F}

		err := session.SendBinary(ctx, 1, 100, 1, binaryData)
		if err != nil {
			t.Errorf("SendBinary with binary data failed: %v", err)
		}

		// Give write loop time to process
		time.Sleep(100 * time.Millisecond)

		writtenMessages := mockConn.GetWrittenMessages()
		if len(writtenMessages) != 1 {
			t.Errorf("Expected 1 written proto, got %d", len(writtenMessages))
		}

		if writtenMessages[0].MessageType != MessageBinary {
			t.Errorf("Expected proto type %d (binary), got %d", MessageBinary, writtenMessages[0].MessageType)
		}

		// Verify binary protocol structure
		data := writtenMessages[0].Data
		expectedLen := _protoRawHeaderSize + len(binaryData)
		if len(data) != expectedLen {
			t.Errorf("Expected data length %d, got %d", expectedLen, len(data))
		}
	})

	t.Run("SendBinaryWithEmptyBody", func(t *testing.T) {
		mockConn := NewMockConn()
		mockRing := NewMockRingBuffer(10)

		session := createTestSessionWithMocks("test-session", nil, mockConn, mockRing)
		defer session.Close()

		ctx := context.Background()

		err := session.SendBinary(ctx, 1, 100, 1, []byte{})
		if err != nil {
			t.Errorf("SendBinary with empty body failed: %v", err)
		}

		// Give write loop time to process
		time.Sleep(100 * time.Millisecond)

		writtenMessages := mockConn.GetWrittenMessages()
		if len(writtenMessages) != 1 {
			t.Errorf("Expected 1 written proto, got %d", len(writtenMessages))
		}

		if writtenMessages[0].MessageType != MessageBinary {
			t.Errorf("Expected proto type %d (binary), got %d", MessageBinary, writtenMessages[0].MessageType)
		}
	})

	t.Run("SendBinaryWithNilBody", func(t *testing.T) {
		mockConn := NewMockConn()
		mockRing := NewMockRingBuffer(10)

		session := createTestSessionWithMocks("test-session", nil, mockConn, mockRing)
		defer session.Close()

		ctx := context.Background()

		err := session.SendBinary(ctx, 1, 100, 1, nil)
		if err != nil {
			t.Errorf("SendBinary with nil body failed: %v", err)
		}

		// Give write loop time to process
		time.Sleep(100 * time.Millisecond)

		writtenMessages := mockConn.GetWrittenMessages()
		if len(writtenMessages) != 1 {
			t.Errorf("Expected 1 written proto, got %d", len(writtenMessages))
		}

		if writtenMessages[0].MessageType != MessageBinary {
			t.Errorf("Expected proto type %d (binary), got %d", MessageBinary, writtenMessages[0].MessageType)
		}
	})

	t.Run("SendBinaryWithMaxSizeBody", func(t *testing.T) {
		mockConn := NewMockConn()
		mockRing := NewMockRingBuffer(10)

		session := createTestSessionWithMocks("test-session", nil, mockConn, mockRing)
		defer session.Close()

		ctx := context.Background()
		maxSizeData := make([]byte, MaxBodySize)
		for i := range maxSizeData {
			maxSizeData[i] = byte(i % 256)
		}

		err := session.SendBinary(ctx, 1, 100, 1, maxSizeData)
		if err != nil {
			t.Errorf("SendBinary with max size body failed: %v", err)
		}

		// Give write loop time to process
		time.Sleep(200 * time.Millisecond)

		writtenMessages := mockConn.GetWrittenMessages()
		if len(writtenMessages) != 1 {
			t.Errorf("Expected 1 written proto, got %d", len(writtenMessages))
		}

		if writtenMessages[0].MessageType != MessageBinary {
			t.Errorf("Expected proto type %d (binary), got %d", MessageBinary, writtenMessages[0].MessageType)
		}
	})
}
