package blazewavepulse

const (
	sessionKey = "sessionKey"
)

const (
	// DefaultBuckets is the default number of session buckets
	DefaultBuckets = 32

	// DefaultReadBufferSize is the default per-connection read buffer. It
	// holds a full frame at MaxBodySize in at most two reads.
	DefaultReadBufferSize = 4096
)

const (
	// MaxBodySize max proto body size
	MaxBodySize = int32(1 << 12)
)

const (
	// Protocol field sizes
	_protoPackSize   = 4
	_protoHeaderSize = 2
	_protoVerSize    = 2
	_protoOpSize     = 4
	_protoSeqSize    = 4

	// Calculated sizes
	_protoRawHeaderSize = _protoPackSize + _protoHeaderSize + _protoVerSize + _protoOpSize + _protoSeqSize
	_protoMaxPackSize   = MaxBodySize + int32(_protoRawHeaderSize)

	// Protocol field offsets
	_protoPackOffset   = 0
	_protoHeaderOffset = _protoPackOffset + _protoPackSize
	_protoVerOffset    = _protoHeaderOffset + _protoHeaderSize
	_protoOpOffset     = _protoVerOffset + _protoVerSize
	_protoSeqOffset    = _protoOpOffset + _protoOpSize
)

const (
	// remove text proto, Only binary proto is supported, improve transmission efficiency
	// MessageText   = 1
	MessageBinary = 2
)
