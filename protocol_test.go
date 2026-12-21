package blazewavepulse

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"reflect"
	"testing"
)

// Mock connection for testing WriteConn functionality
type mockConn struct {
	messageType int
	data        []byte
	writeError  error
	closed      bool
}

func (m *mockConn) WriteMessage(ctx context.Context, messageType int, header []byte, body []byte) error {
	if m.writeError != nil {
		return m.writeError
	}
	m.messageType = messageType
	// For testing, simulate the segmented write by combining header and body
	// In real implementation, this would be true zero-copy
	combined := make([]byte, len(header)+len(body))
	copy(combined, header)
	copy(combined[len(header):], body)
	m.data = combined
	return nil
}

func (m *mockConn) WriteFrame(ctx context.Context, frame []byte) error {
	payload, ok := serverFramePayload(frame)
	if !ok {
		return ErrProtoPackLen
	}
	return m.WriteMessage(ctx, MessageBinary, nil, payload)
}

func (m *mockConn) WriteFrames(ctx context.Context, frames [][]byte) error {
	for _, frame := range frames {
		if err := m.WriteFrame(ctx, frame); err != nil {
			return err
		}
	}
	return nil
}

func (m *mockConn) ReadMessage() (messageType int, data []byte, err error) {
	return 0, nil, nil // Not used in these tests
}

func (m *mockConn) Close() error {
	m.closed = true
	return nil
}

func (m *mockConn) RemoteAddr() string {
	return "127.0.0.1:8080"
}

func (m *mockConn) LocalAddr() string {
	return "127.0.0.1:9090"
}

// Helper function to test the buffer creation logic of WriteConn
func createWriteBuffer(msg *Proto) []byte {
	packLen := _protoRawHeaderSize + len(msg.Body)
	buf := make([]byte, packLen)

	// Write header (same logic as WriteConn)
	binary.BigEndian.PutUint32(buf[_protoPackOffset:], uint32(packLen))
	binary.BigEndian.PutUint16(buf[_protoHeaderOffset:], uint16(_protoRawHeaderSize))
	binary.BigEndian.PutUint16(buf[_protoVerOffset:], uint16(msg.Version))
	binary.BigEndian.PutUint32(buf[_protoOpOffset:], uint32(msg.Operation))
	binary.BigEndian.PutUint32(buf[_protoSeqOffset:], uint32(msg.Sequence))

	// Copy body if exists
	if msg.Body != nil {
		copy(buf[_protoRawHeaderSize:], msg.Body)
	}

	return buf
}

// Helper function to create a valid protocol payload
func createValidPayload(version, operation, sequence int32, body []byte) []byte {
	bodyLen := len(body)
	packLen := _protoRawHeaderSize + bodyLen

	buf := make([]byte, packLen)

	// Write header
	binary.BigEndian.PutUint32(buf[_protoPackOffset:], uint32(packLen))
	binary.BigEndian.PutUint16(buf[_protoHeaderOffset:], uint16(_protoRawHeaderSize))
	binary.BigEndian.PutUint16(buf[_protoVerOffset:], uint16(version))
	binary.BigEndian.PutUint32(buf[_protoOpOffset:], uint32(operation))
	binary.BigEndian.PutUint32(buf[_protoSeqOffset:], uint32(sequence))

	// Copy body if exists
	if body != nil {
		copy(buf[_protoRawHeaderSize:], body)
	}

	return buf
}

func TestMessage_ReadBinary_Success(t *testing.T) {
	tests := []struct {
		name      string
		version   int32
		operation int32
		sequence  int32
		body      []byte
	}{
		{
			name:      "Empty body",
			version:   1,
			operation: 100,
			sequence:  1,
			body:      nil,
		},
		{
			name:      "Small body",
			version:   2,
			operation: 200,
			sequence:  2,
			body:      []byte("hello"),
		},
		{
			name:      "Large body",
			version:   3,
			operation: 300,
			sequence:  3,
			body:      bytes.Repeat([]byte("x"), 1000),
		},
		{
			name:      "Max values",
			version:   65535,      // max uint16
			operation: 2147483647, // max int32
			sequence:  2147483647, // max int32
			body:      []byte("max values test"),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			payload := createValidPayload(tt.version, tt.operation, tt.sequence, tt.body)

			msg := &Proto{}
			err := msg.ReadBinary(payload)

			if err != nil {
				t.Errorf("ReadBinary() error = %v, want nil", err)
				return
			}

			if msg.Version != tt.version {
				t.Errorf("Version = %v, want %v", msg.Version, tt.version)
			}
			if msg.Operation != tt.operation {
				t.Errorf("Operation = %v, want %v", msg.Operation, tt.operation)
			}
			if msg.Sequence != tt.sequence {
				t.Errorf("Sequence = %v, want %v", msg.Sequence, tt.sequence)
			}
			if !bytes.Equal(msg.Body, tt.body) {
				t.Errorf("Body = %v, want %v", msg.Body, tt.body)
			}
		})
	}
}

func TestMessage_ReadBinary_Errors(t *testing.T) {
	tests := []struct {
		name          string
		payload       []byte
		expectedError error
	}{
		{
			name:          "Too short payload",
			payload:       make([]byte, _protoRawHeaderSize-1),
			expectedError: ErrProtoPackLen,
		},
		{
			name:          "Empty payload",
			payload:       []byte{},
			expectedError: ErrProtoPackLen,
		},
		{
			name: "Negative pack length",
			payload: func() []byte {
				buf := make([]byte, _protoRawHeaderSize)
				// Use a very large uint32 value that will be interpreted as negative int32
				binary.BigEndian.PutUint32(buf[_protoPackOffset:], 0xFFFFFFFF)
				binary.BigEndian.PutUint16(buf[_protoHeaderOffset:], uint16(_protoRawHeaderSize))
				return buf
			}(),
			expectedError: ErrProtoPackLen,
		},
		{
			name: "Pack length too large",
			payload: func() []byte {
				buf := make([]byte, _protoRawHeaderSize)
				binary.BigEndian.PutUint32(buf[_protoPackOffset:], uint32(_protoMaxPackSize+1))
				binary.BigEndian.PutUint16(buf[_protoHeaderOffset:], uint16(_protoRawHeaderSize))
				return buf
			}(),
			expectedError: ErrProtoPackLen,
		},
		{
			name: "Invalid header length",
			payload: func() []byte {
				buf := make([]byte, _protoRawHeaderSize)
				binary.BigEndian.PutUint32(buf[_protoPackOffset:], uint32(_protoRawHeaderSize))
				binary.BigEndian.PutUint16(buf[_protoHeaderOffset:], uint16(_protoRawHeaderSize-1))
				return buf
			}(),
			expectedError: ErrProtoHeaderLen,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			msg := &Proto{}
			err := msg.ReadBinary(tt.payload)

			if err != tt.expectedError {
				t.Errorf("ReadBinary() error = %v, want %v", err, tt.expectedError)
			}
		})
	}
}

// ReadText method removed - only binary transmission supported now

// ReadText error tests removed - only binary transmission supported now

func TestMessage_WriteConn_Success(t *testing.T) {
	tests := []struct {
		name            string
		msg             *Proto
		expectedMsgType int
	}{
		{
			name: "Binary proto",
			msg: &Proto{
				Version:   1,
				Operation: 100,
				Sequence:  1,
				Body:      []byte("test binary"),
			},
			expectedMsgType: MessageBinary,
		},
		{
			name: "Binary proto with empty body",
			msg: &Proto{
				Version:   3,
				Operation: 300,
				Sequence:  3,
				Body:      nil,
			},
			expectedMsgType: MessageBinary,
		},
		{
			name: "Binary proto with large body",
			msg: &Proto{
				Version:   4,
				Operation: 400,
				Sequence:  4,
				Body:      bytes.Repeat([]byte("test"), 100),
			},
			expectedMsgType: MessageBinary,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			conn := &mockConn{}
			ctx := context.Background()

			err := tt.msg.WriteConn(ctx, conn)
			if err != nil {
				t.Errorf("WriteConn() error = %v, want nil", err)
				return
			}

			if conn.messageType != tt.expectedMsgType {
				t.Errorf("Written messageType = %v, want %v", conn.messageType, tt.expectedMsgType)
			}

			// Verify binary protocol format
			if len(conn.data) < _protoRawHeaderSize {
				t.Errorf("Binary data too short: %d bytes", len(conn.data))
				return
			}

			// Read back and verify
			readMsg := &Proto{}
			err = readMsg.ReadBinary(conn.data)
			if err != nil {
				t.Errorf("Failed to read back binary data: %v", err)
				return
			}

			if readMsg.Version != tt.msg.Version {
				t.Errorf("Read back Version = %v, want %v", readMsg.Version, tt.msg.Version)
			}
			if readMsg.Operation != tt.msg.Operation {
				t.Errorf("Read back Operation = %v, want %v", readMsg.Operation, tt.msg.Operation)
			}
			if readMsg.Sequence != tt.msg.Sequence {
				t.Errorf("Read back Sequence = %v, want %v", readMsg.Sequence, tt.msg.Sequence)
			}
			if !bytes.Equal(readMsg.Body, tt.msg.Body) {
				t.Errorf("Read back Body = %v, want %v", readMsg.Body, tt.msg.Body)
			}
		})
	}
}

func TestMessage_WriteConn_Errors(t *testing.T) {
	tests := []struct {
		name          string
		msg           *Proto
		conn          ConnInterface
		expectedError error
	}{
		{
			name:          "Nil proto",
			msg:           nil,
			conn:          &mockConn{},
			expectedError: ErrMessageNil,
		},
		{
			name: "Nil connection",
			msg: &Proto{
				Version:   1,
				Operation: 100,
				Sequence:  1,
				Body:      []byte("test"),
			},
			conn:          nil,
			expectedError: ErrConnNil,
		},
		{
			name: "Valid binary proto",
			msg: &Proto{
				Version:   1,
				Operation: 100,
				Sequence:  1,
				Body:      []byte("test"),
			},
			conn:          &mockConn{},
			expectedError: nil,
		},
		{
			name: "Connection write error",
			msg: &Proto{
				Version:   1,
				Operation: 100,
				Sequence:  1,
				Body:      []byte("test"),
			},
			conn: &mockConn{
				writeError: errors.New("connection write error"),
			},
			expectedError: errors.New("connection write error"),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			err := tt.msg.WriteConn(ctx, tt.conn)

			if tt.expectedError == nil {
				if err != nil {
					t.Errorf("WriteConn() error = %v, want nil", err)
				}
			} else {
				if err == nil {
					t.Errorf("WriteConn() error = nil, want %v", tt.expectedError)
				} else if err.Error() != tt.expectedError.Error() {
					t.Errorf("WriteConn() error = %v, want %v", err, tt.expectedError)
				}
			}
		})
	}
}

func TestMessage_WriteBuffer_Creation(t *testing.T) {
	tests := []struct {
		name      string
		version   int32
		operation int32
		sequence  int32
		body      []byte
	}{
		{
			name:      "Empty body",
			version:   1,
			operation: 100,
			sequence:  1,
			body:      nil,
		},
		{
			name:      "Small body",
			version:   2,
			operation: 200,
			sequence:  2,
			body:      []byte("hello world"),
		},
		{
			name:      "Large body",
			version:   3,
			operation: 300,
			sequence:  3,
			body:      bytes.Repeat([]byte("test"), 250),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			msg := &Proto{
				Version:   tt.version,
				Operation: tt.operation,
				Sequence:  tt.sequence,
				Body:      tt.body,
			}

			// Test the buffer creation logic (what WriteConn does internally)
			writtenData := createWriteBuffer(msg)
			expectedLen := _protoRawHeaderSize + len(tt.body)
			if len(writtenData) != expectedLen {
				t.Errorf("Written data length = %d, want %d", len(writtenData), expectedLen)
			}

			// Verify the written data can be read back correctly
			readBackMsg := &Proto{}
			err := readBackMsg.ReadBinary(writtenData)
			if err != nil {
				t.Errorf("Failed to read back written data: %v", err)
				return
			}

			if readBackMsg.Version != tt.version {
				t.Errorf("Read back Version = %v, want %v", readBackMsg.Version, tt.version)
			}
			if readBackMsg.Operation != tt.operation {
				t.Errorf("Read back Operation = %v, want %v", readBackMsg.Operation, tt.operation)
			}
			if readBackMsg.Sequence != tt.sequence {
				t.Errorf("Read back Sequence = %v, want %v", readBackMsg.Sequence, tt.sequence)
			}
			if !bytes.Equal(readBackMsg.Body, tt.body) {
				t.Errorf("Read back Body = %v, want %v", readBackMsg.Body, tt.body)
			}
		})
	}
}

// Note: WriteConn and Send methods require blazewave.Conn interface
// and are tested indirectly through buffer creation and round-trip tests

func TestMessage_Reset(t *testing.T) {
	msg := &Proto{
		Version:   123,
		Operation: 456,
		Sequence:  789,
		Body:      []byte("test body"),
	}

	msg.Reset()

	if msg.Version != 0 {
		t.Errorf("After Reset(), Version = %v, want 0", msg.Version)
	}
	if msg.Operation != 0 {
		t.Errorf("After Reset(), Operation = %v, want 0", msg.Operation)
	}
	if msg.Sequence != 0 {
		t.Errorf("After Reset(), Sequence = %v, want 0", msg.Sequence)
	}
	if msg.Body != nil {
		t.Errorf("After Reset(), Body = %v, want nil", msg.Body)
	}
}

func TestMessage_Init(t *testing.T) {
	tests := []struct {
		name      string
		version   int32
		operation int32
		sequence  int32
		body      []byte
	}{
		{
			name:      "All fields set",
			version:   1,
			operation: 100,
			sequence:  1,
			body:      []byte("test body"),
		},
		{
			name:      "Nil body",
			version:   2,
			operation: 200,
			sequence:  2,
			body:      nil,
		},
		{
			name:      "Empty body",
			version:   3,
			operation: 300,
			sequence:  3,
			body:      []byte{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			msg := &Proto{}
			msg.Init(tt.version, tt.operation, tt.sequence, tt.body)

			if msg.Version != tt.version {
				t.Errorf("Init() Version = %v, want %v", msg.Version, tt.version)
			}
			if msg.Operation != tt.operation {
				t.Errorf("Init() Operation = %v, want %v", msg.Operation, tt.operation)
			}
			if msg.Sequence != tt.sequence {
				t.Errorf("Init() Sequence = %v, want %v", msg.Sequence, tt.sequence)
			}
			if !reflect.DeepEqual(msg.Body, tt.body) {
				t.Errorf("Init() Body = %v, want %v", msg.Body, tt.body)
			}
		})
	}
}

// InitText method removed - only binary transmission supported now

func TestMessage_RoundTrip(t *testing.T) {
	tests := []struct {
		name string
		msg  *Proto
	}{
		{
			name: "Complete proto",
			msg: &Proto{
				Version:   1,
				Operation: 100,
				Sequence:  1,
				Body:      []byte("Hello, BlazeWave!"),
			},
		},
		{
			name: "Zero values",
			msg: &Proto{
				Version:   0,
				Operation: 0,
				Sequence:  0,
				Body:      nil,
			},
		},
		{
			name: "Large proto",
			msg: &Proto{
				Version:   65535,
				Operation: 2147483647,
				Sequence:  2147483647,
				Body:      bytes.Repeat([]byte("Large proto test "), 100),
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Create write buffer (simulates WriteConn buffer creation)
			payload := createWriteBuffer(tt.msg)

			// Read proto back
			readMsg := &Proto{}
			err := readMsg.ReadBinary(payload)
			if err != nil {
				t.Errorf("ReadBinary() error = %v", err)
				return
			}

			// Compare messages
			if readMsg.Version != tt.msg.Version {
				t.Errorf("RoundTrip Version = %v, want %v", readMsg.Version, tt.msg.Version)
			}
			if readMsg.Operation != tt.msg.Operation {
				t.Errorf("RoundTrip Operation = %v, want %v", readMsg.Operation, tt.msg.Operation)
			}
			if readMsg.Sequence != tt.msg.Sequence {
				t.Errorf("RoundTrip Sequence = %v, want %v", readMsg.Sequence, tt.msg.Sequence)
			}
			if !bytes.Equal(readMsg.Body, tt.msg.Body) {
				t.Errorf("RoundTrip Body = %v, want %v", readMsg.Body, tt.msg.Body)
			}
		})
	}
}

func TestMessage_ProtocolConstants(t *testing.T) {
	// Verify protocol constants are correct
	expectedRawHeaderSize := 4 + 2 + 2 + 4 + 4 // pack + header + ver + op + seq
	if _protoRawHeaderSize != expectedRawHeaderSize {
		t.Errorf("_protoRawHeaderSize = %d, want %d", _protoRawHeaderSize, expectedRawHeaderSize)
	}

	expectedMaxPackSize := MaxBodySize + int32(_protoRawHeaderSize)
	if _protoMaxPackSize != expectedMaxPackSize {
		t.Errorf("_protoMaxPackSize = %d, want %d", _protoMaxPackSize, expectedMaxPackSize)
	}
}

func TestMessage_EdgeCases(t *testing.T) {
	t.Run("Proto with maximum body size", func(t *testing.T) {
		maxBody := make([]byte, MaxBodySize)
		for i := range maxBody {
			maxBody[i] = byte(i % 256)
		}

		msg := &Proto{
			Version:   1,
			Operation: 100,
			Sequence:  1,
			Body:      maxBody,
		}

		// Create write buffer
		payload := createWriteBuffer(msg)

		// Read back and verify
		readMsg := &Proto{}
		err := readMsg.ReadBinary(payload)
		if err != nil {
			t.Errorf("ReadBinary() with max body size error = %v", err)
			return
		}

		if !bytes.Equal(readMsg.Body, maxBody) {
			t.Error("Max size body not preserved in round trip")
		}
	})

	t.Run("Multiple Reset calls", func(t *testing.T) {
		msg := &Proto{
			Version:   123,
			Operation: 456,
			Sequence:  789,
			Body:      []byte("test"),
		}

		// Multiple resets should be safe
		msg.Reset()
		msg.Reset()
		msg.Reset()

		if msg.Version != 0 || msg.Operation != 0 || msg.Sequence != 0 || msg.Body != nil {
			t.Error("Multiple Reset() calls should be safe")
		}
	})

	t.Run("Init after Reset", func(t *testing.T) {
		msg := &Proto{
			Version:   999,
			Operation: 888,
			Sequence:  777,
			Body:      []byte("old data"),
		}

		msg.Reset()
		msg.Init(1, 100, 1, []byte("new data"))

		if msg.Version != 1 || msg.Operation != 100 || msg.Sequence != 1 {
			t.Error("Init after Reset failed")
		}
		if !bytes.Equal(msg.Body, []byte("new data")) {
			t.Error("Init body after Reset failed")
		}
	})
}

func TestMessage_Binary_Handling(t *testing.T) {
	t.Run("binary proto WriteConn", func(t *testing.T) {
		// Test that binary proto works correctly
		msg := &Proto{
			Version:   1,
			Operation: 100,
			Sequence:  1,
			Body:      []byte("test"),
		}

		conn := &mockConn{}
		ctx := context.Background()

		err := msg.WriteConn(ctx, conn)
		if err != nil {
			t.Errorf("Unexpected error: %v", err)
		}
	})

	t.Run("binary proto round trip", func(t *testing.T) {
		// Create binary proto
		binaryMsg := &Proto{
			Version:   1,
			Operation: 100,
			Sequence:  1,
			Body:      []byte("test proto"),
		}

		binaryConn := &mockConn{}
		ctx := context.Background()

		// Write binary proto
		err := binaryMsg.WriteConn(ctx, binaryConn)
		if err != nil {
			t.Errorf("Binary WriteConn() error = %v", err)
		}

		// Verify binary data can be read with ReadBinary
		readBinary := &Proto{}
		err = readBinary.ReadBinary(binaryConn.data)
		if err != nil {
			t.Errorf("ReadBinary() error = %v", err)
		}

		// Verify content matches
		if readBinary.Version != binaryMsg.Version ||
			readBinary.Operation != binaryMsg.Operation ||
			readBinary.Sequence != binaryMsg.Sequence ||
			!bytes.Equal(readBinary.Body, binaryMsg.Body) {
			t.Error("Binary proto content should match after read back")
		}
	})
}

// writeText method removed - only binary transmission supported now

// writeText error tests removed - only binary transmission supported now

func TestMessage_writeBinary(t *testing.T) {
	tests := []struct {
		name      string
		msg       *Proto
		expectErr bool
	}{
		{
			name: "Valid proto",
			msg: &Proto{
				Version:   1,
				Operation: 100,
				Sequence:  1,
				Body:      []byte("test body"),
			},
			expectErr: false,
		},
		{
			name: "Empty body",
			msg: &Proto{
				Version:   2,
				Operation: 200,
				Sequence:  2,
				Body:      []byte{},
			},
			expectErr: false,
		},
		{
			name: "Nil body",
			msg: &Proto{
				Version:   3,
				Operation: 300,
				Sequence:  3,
				Body:      nil,
			},
			expectErr: false,
		},
		{
			name: "Large body",
			msg: &Proto{
				Version:   4,
				Operation: 400,
				Sequence:  4,
				Body:      bytes.Repeat([]byte("x"), 1000),
			},
			expectErr: false,
		},
		{
			name: "Maximum values",
			msg: &Proto{
				Version:   65535,
				Operation: 2147483647,
				Sequence:  2147483647,
				Body:      []byte("max values"),
			},
			expectErr: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			conn := &mockConn{}
			ctx := context.Background()

			err := tt.msg.writeBinary(ctx, conn)

			if tt.expectErr && err == nil {
				t.Error("writeBinary() expected error but got nil")
			}
			if !tt.expectErr && err != nil {
				t.Errorf("writeBinary() unexpected error = %v", err)
			}

			if !tt.expectErr {

				// Verify binary protocol content
				readMsg := &Proto{}
				err = readMsg.ReadBinary(conn.data)
				if err != nil {
					t.Errorf("Failed to read back binary data: %v", err)
				}

				if readMsg.Version != tt.msg.Version {
					t.Errorf("Binary readback Version = %v, want %v", readMsg.Version, tt.msg.Version)
				}
				if readMsg.Operation != tt.msg.Operation {
					t.Errorf("Binary readback Operation = %v, want %v", readMsg.Operation, tt.msg.Operation)
				}
				if readMsg.Sequence != tt.msg.Sequence {
					t.Errorf("Binary readback Sequence = %v, want %v", readMsg.Sequence, tt.msg.Sequence)
				}
				if !bytes.Equal(readMsg.Body, tt.msg.Body) {
					t.Errorf("Binary readback Body = %v, want %v", readMsg.Body, tt.msg.Body)
				}

				// Verify binary protocol structure
				expectedLen := _protoRawHeaderSize + len(tt.msg.Body)
				if len(conn.data) != expectedLen {
					t.Errorf("Binary data length = %d, want %d", len(conn.data), expectedLen)
				}
			}
		})
	}
}

func TestMessage_writeBinary_Errors(t *testing.T) {
	tests := []struct {
		name          string
		msg           *Proto
		conn          ConnInterface
		expectedError error
	}{
		{
			name:          "Nil proto",
			msg:           nil,
			conn:          &mockConn{},
			expectedError: ErrMessageNil,
		},
		{
			name: "Nil connection",
			msg: &Proto{
				Version:   1,
				Operation: 100,
				Sequence:  1,
				Body:      []byte("test"),
			},
			conn:          nil,
			expectedError: ErrConnNil,
		},
		{
			name: "Connection write error",
			msg: &Proto{
				Version:   1,
				Operation: 100,
				Sequence:  1,
				Body:      []byte("test"),
			},
			conn: &mockConn{
				writeError: errors.New("connection write error"),
			},
			expectedError: errors.New("connection write error"),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			err := tt.msg.writeBinary(ctx, tt.conn)

			if err == nil {
				t.Errorf("writeBinary() error = nil, want %v", tt.expectedError)
			} else if err.Error() != tt.expectedError.Error() {
				t.Errorf("writeBinary() error = %v, want %v", err, tt.expectedError)
			}
		})
	}
}

// Benchmark tests
func BenchmarkMessage_ReadBinary(b *testing.B) {
	payload := createValidPayload(1, 100, 1, []byte("benchmark test body"))
	msg := &Proto{}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		msg.Reset()
		_ = msg.ReadBinary(payload)
	}
}

func BenchmarkMessage_WriteBuffer(b *testing.B) {
	msg := &Proto{
		Version:   1,
		Operation: 100,
		Sequence:  1,
		Body:      []byte("benchmark test body"),
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = createWriteBuffer(msg)
	}
}

func BenchmarkMessage_Reset(b *testing.B) {
	msg := &Proto{
		Version:   1,
		Operation: 100,
		Sequence:  1,
		Body:      []byte("benchmark test"),
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		msg.Reset()
		msg.Init(1, 100, 1, []byte("benchmark test"))
	}
}

func BenchmarkMessage_Init(b *testing.B) {
	msg := &Proto{}
	body := []byte("benchmark test body")

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		msg.Init(1, 100, 1, body)
	}
}

func BenchmarkMessage_RoundTrip(b *testing.B) {
	msg := &Proto{
		Version:   1,
		Operation: 100,
		Sequence:  1,
		Body:      []byte("benchmark round trip test"),
	}
	readMsg := &Proto{}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		payload := createWriteBuffer(msg)
		readMsg.Reset()
		_ = readMsg.ReadBinary(payload)
	}
}

func BenchmarkMessage_WriteConn_Binary(b *testing.B) {
	msg := &Proto{
		Version:   1,
		Operation: 100,
		Sequence:  1,
		Body:      []byte("benchmark test body"),
	}
	conn := &mockConn{}
	ctx := context.Background()

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = msg.WriteConn(ctx, conn)
	}
}

func TestWriteConnFallsBackFromSharedWire(t *testing.T) {
	body := []byte("fallback-wire")
	msg := &Proto{Version: 1, Operation: 2, Sequence: 3, Body: body}
	conn := &mockConn{}
	if err := msg.WriteConn(context.Background(), conn); err != nil {
		t.Fatal(err)
	}
	var decoded Proto
	if err := decoded.ReadBinary(conn.data); err != nil {
		t.Fatal(err)
	}
	if decoded.Sequence != 3 || !bytes.Equal(decoded.Body, body) {
		t.Fatalf("decoded = %+v", decoded)
	}
}

func TestServerFramePayloadRejectsShortFrames(t *testing.T) {
	if _, ok := serverFramePayload([]byte{0x82}); ok {
		t.Fatal("short frame should fail")
	}
	if _, ok := serverFramePayload([]byte{0x82, 126, 0}); ok {
		t.Fatal("short 16-bit frame should fail")
	}
	if _, ok := serverFramePayload([]byte{0x82, 127, 0, 0, 0, 0, 0, 0, 0}); ok {
		t.Fatal("short 64-bit frame should fail")
	}
	frame := []byte{0x82, 1, 'a'}
	payload, ok := serverFramePayload(frame)
	if !ok || !bytes.Equal(payload, []byte("a")) {
		t.Fatalf("payload = %q ok=%v", payload, ok)
	}
	wide := []byte{0x82, 126, 0, 1, 'b'}
	payload, ok = serverFramePayload(wide)
	if !ok || !bytes.Equal(payload, []byte("b")) {
		t.Fatalf("16-bit payload = %q ok=%v", payload, ok)
	}
	huge := make([]byte, 10+1)
	huge[0] = 0x82
	huge[1] = 127
	huge[9] = 1
	huge[10] = 'c'
	payload, ok = serverFramePayload(huge)
	if !ok || !bytes.Equal(payload, []byte("c")) {
		t.Fatalf("64-bit payload = %q ok=%v", payload, ok)
	}
}

func TestWriteConnRejectsBrokenSharedWire(t *testing.T) {
	if _, ok := serverFramePayload([]byte{0x82}); ok {
		t.Fatal("expected broken wire to fail")
	}
}
