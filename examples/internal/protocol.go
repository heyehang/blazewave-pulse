package internal

import (
	"encoding/json"
	"time"
)

// Protocol constants
const (
	// Common operations
	OpError int32 = 99

	// Chat operations
	OpUserJoin      int32 = 0
	OpUserMessage   int32 = 1
	OpSystemMessage int32 = 2
	OpUserLeave     int32 = 3

	// Mascot operations
	OpUserRegister   int32 = 0
	OpMascotMove     int32 = 1
	OpMascotPosition int32 = 2
	OpUserJoined     int32 = 3
	OpUserLeft       int32 = 4
	OpUsersList      int32 = 5
)

// ProtocolEncoder defines the interface for encoding protocol messages
type ProtocolEncoder interface {
	Encode(operation int32, data interface{}) ([]byte, error)
}

// ProtocolDecoder defines the interface for decoding protocol messages
type ProtocolDecoder interface {
	Decode(data []byte) (operation int32, body []byte, err error)
}

// JSONProtocolEncoder implements ProtocolEncoder using JSON
type JSONProtocolEncoder struct{}

// Encode encodes data to JSON bytes
func (e *JSONProtocolEncoder) Encode(operation int32, data interface{}) ([]byte, error) {
	return json.Marshal(data)
}

// JSONProtocolDecoder implements ProtocolDecoder using JSON
type JSONProtocolDecoder struct{}

// Decode decodes JSON bytes to operation and body
func (d *JSONProtocolDecoder) Decode(data []byte) (operation int32, body []byte, err error) {
	// For JSON protocol, we assume the operation is embedded in the data
	// This is a simplified implementation - in practice, you might want to use a more structured approach
	return 0, data, nil
}

// TimeNow returns current time formatted for display
func TimeNow() string {
	return time.Now().Format("15:04:05")
}
