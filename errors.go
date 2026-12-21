package blazewavepulse

import "errors"

var (
	// ring
	ErrRingEmpty = errors.New("ring buffer empty")
	ErrRingFull  = errors.New("ring buffer full")
	ErrRingNil   = errors.New("ring buffer is nil")

	// proto
	ErrProtoPackLen   = errors.New("proto pack len error")
	ErrProtoHeaderLen = errors.New("proto header len error")

	// config
	ErrInvalidBucketCount = errors.New("bucket count must be a power of 2")

	// proto
	ErrMessageNil = errors.New("proto is nil")

	// conn
	ErrConnNil = errors.New("connection is nil")

	// outbound
	ErrWriteStalled = errors.New("session write stalled")
)
