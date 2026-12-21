package blazewavepulse

import (
	"math/bits"
	"time"
)

// Config defines the configuration for BlazeWavePulse
type Config struct {

	// Manager configuration
	BucketCount int `json:"bucket_count,omitempty"`

	// HeartbeatInterval sets the interval for heartbeat ping messages.
	// If set to 0, heartbeat is disabled.
	// Default is 8 seconds.
	HeartbeatInterval time.Duration `json:"heartbeat_interval,omitempty"`

	// HeartbeatTimeout sets the timeout for heartbeat pong responses.
	// If no pong is received within this timeout, the connection is closed.
	// Default is 10 seconds.
	HeartbeatTimeout time.Duration `json:"heartbeat_timeout,omitempty"`

	// ReadBufferSize is the read buffer each connection holds for its whole
	// life, in bytes. Frames larger than the buffer are still read in full.
	// Ignored when the ring pool is supplied with WithBlazeWavePulsePool.
	// Default is 4096.
	ReadBufferSize int `json:"read_buffer_size,omitempty"`

	// DiscardRequest stops sessions from keeping the upgrade *http.Request,
	// which holds its headers, URL and context (about 1.5 KiB per
	// connection). Session.Request then returns nil; copy what you need into
	// the session metadata instead.
	DiscardRequest bool `json:"discard_request,omitempty"`

	// Session configuration
	SessionConfig *SessionConfig `json:"session_config"`
}

// SessionConfig defines session-related configuration
type SessionConfig struct {
	// WriteLoopSleepDuration is the sleep duration when no messages are available
	WriteLoopSleepDuration time.Duration `json:"write_loop_sleep_duration"`

	// WriteStallLimit is how long a write may block before new messages fail
	// with ErrWriteStalled. After that limit the session is closed.
	WriteStallLimit time.Duration `json:"write_stall_limit"`

	// Ring buffer configuration
	RingConfig *RingConfig `json:"ring_config"`
}

// RingConfig defines ring buffer configuration
type RingConfig struct {
	// RingSize is the starting size for session ring buffers.
	RingSize int `json:"ring_size"`

	// MaxRingSize is the cap for doubling growth when the ring is full.
	// Growth returns the previous slot array to a process-held free list.
	MaxRingSize int `json:"max_ring_size"`
}

// DefaultConfig returns a configuration with sensible defaults
func DefaultConfig() *Config {
	return &Config{
		BucketCount:       DefaultBuckets,
		HeartbeatInterval: 8 * time.Second,
		HeartbeatTimeout:  10 * time.Second,
		ReadBufferSize:    DefaultReadBufferSize,
		SessionConfig: &SessionConfig{
			RingConfig: &RingConfig{
				RingSize:    7,
				MaxRingSize: 1024,
			},
			WriteLoopSleepDuration: 100 * time.Microsecond,
			WriteStallLimit:        30 * time.Second,
		},
	}
}

// Validate validates the configuration and sets defaults where needed
func (c *Config) Validate() error {
	if c.BucketCount == 0 {
		c.BucketCount = DefaultBuckets
	}

	if c.BucketCount&(c.BucketCount-1) != 0 {
		c.BucketCount = nextPowerOfTwo(c.BucketCount)
	}

	if c.HeartbeatInterval < 0 {
		c.HeartbeatInterval = 8 * time.Second
	}

	if c.HeartbeatTimeout < 0 {
		c.HeartbeatTimeout = 10 * time.Second
	}

	if c.ReadBufferSize <= 0 {
		c.ReadBufferSize = DefaultReadBufferSize
	}

	if c.SessionConfig == nil {
		c.SessionConfig = &SessionConfig{}
	}
	if c.SessionConfig.RingConfig == nil {
		c.SessionConfig.RingConfig = &RingConfig{}
	}

	if c.SessionConfig.RingConfig.RingSize <= 0 {
		c.SessionConfig.RingConfig.RingSize = 7
	}

	if c.SessionConfig.RingConfig.MaxRingSize <= 0 {
		c.SessionConfig.RingConfig.MaxRingSize = 1024
	}
	if c.SessionConfig.RingConfig.MaxRingSize < c.SessionConfig.RingConfig.RingSize {
		c.SessionConfig.RingConfig.MaxRingSize = c.SessionConfig.RingConfig.RingSize
	}

	if c.SessionConfig.WriteLoopSleepDuration <= 0 {
		c.SessionConfig.WriteLoopSleepDuration = 100 * time.Microsecond
	}

	if c.SessionConfig.WriteStallLimit <= 0 {
		c.SessionConfig.WriteStallLimit = 30 * time.Second
	}

	return nil
}

// Clone creates a deep copy of the SessionConfig
func (c *SessionConfig) Clone() *SessionConfig {
	return &SessionConfig{
		WriteLoopSleepDuration: c.WriteLoopSleepDuration,
		WriteStallLimit:        c.WriteStallLimit,
		RingConfig:             c.RingConfig.Clone(),
	}
}

// Clone creates a deep copy of the RingConfig
func (c *RingConfig) Clone() *RingConfig {
	return &RingConfig{
		RingSize:    c.RingSize,
		MaxRingSize: c.MaxRingSize,
	}
}

// Clone creates a deep copy of the Config
func (c *Config) Clone() *Config {
	clone := *c
	clone.SessionConfig = c.SessionConfig.Clone()
	return &clone
}

// nextPowerOfTwo returns the smallest power of two that is >= n.
func nextPowerOfTwo(n int) int {
	if n <= 1 {
		return 1
	}
	return 1 << uint(bits.Len(uint(n-1)))
}
