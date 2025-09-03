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
	// Default is 0 (disabled).
	HeartbeatInterval time.Duration `json:"heartbeat_interval,omitempty"`

	// HeartbeatTimeout sets the timeout for heartbeat pong responses.
	// If no pong is received within this timeout, the connection is closed.
	// Default is 10 seconds.
	HeartbeatTimeout time.Duration `json:"heartbeat_timeout,omitempty"`

	// Session configuration
	SessionConfig *SessionConfig `json:"session_config"`
}

// SessionConfig defines session-related configuration
type SessionConfig struct {
	// WriteLoopSleepDuration is the sleep duration when no messages are available
	WriteLoopSleepDuration time.Duration `json:"write_loop_sleep_duration"`

	// Ring buffer configuration
	RingConfig *RingConfig `json:"ring_config"`
}

// RingConfig defines ring buffer configuration
type RingConfig struct {
	// DefaultRingSize is the default size for session ring buffers
	RingSize int `json:"ring_size"`
}

// DefaultConfig returns a configuration with sensible defaults
func DefaultConfig() *Config {
	return &Config{
		BucketCount:       DefaultBuckets,
		HeartbeatInterval: 0,
		HeartbeatTimeout:  0,
		SessionConfig: &SessionConfig{
			RingConfig: &RingConfig{
				RingSize: 7,
			},
			WriteLoopSleepDuration: 100 * time.Microsecond,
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
		c.HeartbeatTimeout = 2 * time.Second
	}

	if c.SessionConfig.RingConfig.RingSize <= 0 {
		c.SessionConfig.RingConfig.RingSize = 7
	}

	if c.SessionConfig.WriteLoopSleepDuration <= 0 {
		c.SessionConfig.WriteLoopSleepDuration = 100 * time.Microsecond
	}

	return nil
}

// Clone creates a deep copy of the SessionConfig
func (c *SessionConfig) Clone() *SessionConfig {
	return &SessionConfig{
		WriteLoopSleepDuration: c.WriteLoopSleepDuration,
		RingConfig:             c.RingConfig.Clone(),
	}
}

// Clone creates a deep copy of the RingConfig
func (c *RingConfig) Clone() *RingConfig {
	return &RingConfig{
		RingSize: c.RingSize,
	}
}

// Clone creates a deep copy of the Config
func (c *Config) Clone() *Config {
	clone := *c
	clone.SessionConfig = c.SessionConfig.Clone()
	return &clone
}

// nextPowerOfTwo get the next power of two.
func nextPowerOfTwo(n int) int {
	if n <= 0 {
		return 1
	}
	return 1 << uint(bits.Len(uint(n)))
}
