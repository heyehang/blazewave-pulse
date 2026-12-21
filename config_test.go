package blazewavepulse

import (
	"reflect"
	"testing"
	"time"
)

func TestDefaultConfig(t *testing.T) {
	config := DefaultConfig()

	if config == nil {
		t.Fatal("DefaultConfig should not return nil")
	}

	// Test Config level defaults
	if config.BucketCount != DefaultBuckets {
		t.Errorf("Expected BucketCount %d, got %d", DefaultBuckets, config.BucketCount)
	}

	if config.HeartbeatInterval != 8*time.Second {
		t.Errorf("Expected HeartbeatInterval %v, got %v", 8*time.Second, config.HeartbeatInterval)
	}

	if config.HeartbeatTimeout != 10*time.Second {
		t.Errorf("Expected HeartbeatTimeout %v, got %v", 10*time.Second, config.HeartbeatTimeout)
	}

	// Test SessionConfig structure and defaults
	if config.SessionConfig == nil {
		t.Fatal("SessionConfig should not be nil")
	}

	if config.SessionConfig.WriteLoopSleepDuration != 100*time.Microsecond {
		t.Errorf("Expected WriteLoopSleepDuration %v, got %v",
			100*time.Microsecond, config.SessionConfig.WriteLoopSleepDuration)
	}

	if config.SessionConfig.RingConfig == nil {
		t.Fatal("RingConfig should not be nil")
	}

	if config.SessionConfig.RingConfig.RingSize != 7 {
		t.Errorf("Expected RingSize 7, got %d", config.SessionConfig.RingConfig.RingSize)
	}

	// Test immutability between calls
	config2 := DefaultConfig()
	if config == config2 {
		t.Error("DefaultConfig should return separate instances")
	}

	if !reflect.DeepEqual(config, config2) {
		t.Error("DefaultConfig should return identical configurations")
	}
}

func TestConfigValidate(t *testing.T) {
	tests := []struct {
		name    string
		setup   func(*Config)
		wantErr error
		checkFn func(*testing.T, *Config)
	}{
		{
			name:    "ValidConfig",
			setup:   func(c *Config) {},
			wantErr: nil,
		},
		{
			name:    "ZeroBucketCount",
			setup:   func(c *Config) { c.BucketCount = 0 },
			wantErr: nil,
			checkFn: func(t *testing.T, c *Config) {
				if c.BucketCount != DefaultBuckets {
					t.Errorf("Expected BucketCount to be corrected to %d, got %d", DefaultBuckets, c.BucketCount)
				}
			},
		},
		{
			name:    "InvalidBucketCount",
			setup:   func(c *Config) { c.BucketCount = 3 }, // Not power of 2
			wantErr: nil,
			checkFn: func(t *testing.T, c *Config) {
				if c.BucketCount != 4 {
					t.Errorf("Expected BucketCount to be corrected to 4, got %d", c.BucketCount)
				}
			},
		},
		{
			name:    "ValidPowerOfTwoBuckets",
			setup:   func(c *Config) { c.BucketCount = 16 },
			wantErr: nil,
		},
		{
			name:    "NegativeHeartbeatInterval",
			setup:   func(c *Config) { c.HeartbeatInterval = -5 * time.Second },
			wantErr: nil,
			checkFn: func(t *testing.T, c *Config) {
				if c.HeartbeatInterval != 8*time.Second {
					t.Errorf("Expected HeartbeatInterval to be corrected to %v, got %v", 8*time.Second, c.HeartbeatInterval)
				}
			},
		},
		{
			name:    "NegativeHeartbeatTimeout",
			setup:   func(c *Config) { c.HeartbeatTimeout = -100 * time.Millisecond },
			wantErr: nil,
			checkFn: func(t *testing.T, c *Config) {
				if c.HeartbeatTimeout != 10*time.Second {
					t.Errorf("Expected HeartbeatTimeout to be corrected to %v, got %v", 10*time.Second, c.HeartbeatTimeout)
				}
			},
		},
		{
			name:    "InvalidRingSize",
			setup:   func(c *Config) { c.SessionConfig.RingConfig.RingSize = -1 },
			wantErr: nil,
			checkFn: func(t *testing.T, c *Config) {
				if c.SessionConfig.RingConfig.RingSize != 7 {
					t.Errorf("Expected RingSize to be corrected to 7, got %d", c.SessionConfig.RingConfig.RingSize)
				}
			},
		},
		{
			name:    "InvalidWriteLoopSleepDuration",
			setup:   func(c *Config) { c.SessionConfig.WriteLoopSleepDuration = -50 * time.Microsecond },
			wantErr: nil,
			checkFn: func(t *testing.T, c *Config) {
				if c.SessionConfig.WriteLoopSleepDuration != 100*time.Microsecond {
					t.Errorf("Expected WriteLoopSleepDuration to be corrected to %v, got %v",
						100*time.Microsecond, c.SessionConfig.WriteLoopSleepDuration)
				}
			},
		},
		{
			name: "MultipleCorrections",
			setup: func(c *Config) {
				c.BucketCount = 0
				c.HeartbeatInterval = -1 * time.Second
				c.HeartbeatTimeout = -1 * time.Millisecond
				c.SessionConfig.WriteLoopSleepDuration = -1 * time.Microsecond
				c.SessionConfig.RingConfig.RingSize = 0
			},
			wantErr: nil,
			checkFn: func(t *testing.T, c *Config) {
				if c.BucketCount != DefaultBuckets {
					t.Errorf("BucketCount not corrected")
				}
				if c.HeartbeatInterval != 8*time.Second {
					t.Errorf("HeartbeatInterval not corrected")
				}
				if c.HeartbeatTimeout != 10*time.Second {
					t.Errorf("HeartbeatTimeout not corrected")
				}
				if c.SessionConfig.WriteLoopSleepDuration != 100*time.Microsecond {
					t.Errorf("WriteLoopSleepDuration not corrected")
				}
				if c.SessionConfig.RingConfig.RingSize != 7 {
					t.Errorf("RingSize not corrected")
				}
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			config := DefaultConfig()
			tt.setup(config)

			err := config.Validate()
			if tt.wantErr != nil {
				if err != tt.wantErr {
					t.Errorf("Expected error %v, got %v", tt.wantErr, err)
				}
				return
			}

			if err != nil {
				t.Errorf("Unexpected error: %v", err)
				return
			}

			if tt.checkFn != nil {
				tt.checkFn(t, config)
			}
		})
	}
}

func TestConfigClone(t *testing.T) {
	original := DefaultConfig()

	// Modify original to have different values
	original.BucketCount = 64
	original.HeartbeatInterval = 10 * time.Second
	original.HeartbeatTimeout = 200 * time.Millisecond
	original.SessionConfig.WriteLoopSleepDuration = 200 * time.Microsecond
	original.SessionConfig.RingConfig.RingSize = 10

	cloned := original.Clone()

	// Test deep cloning
	if original == cloned {
		t.Error("Clone should return a different instance")
	}

	if original.SessionConfig == cloned.SessionConfig {
		t.Error("SessionConfig should be deeply cloned")
	}

	if original.SessionConfig.RingConfig == cloned.SessionConfig.RingConfig {
		t.Error("RingConfig should be deeply cloned")
	}

	// Test value equality
	if !reflect.DeepEqual(original, cloned) {
		t.Error("Cloned config should have the same values as original")
	}

	// Test independence after modification
	original.BucketCount = 128
	original.SessionConfig.WriteLoopSleepDuration = 500 * time.Microsecond
	original.SessionConfig.RingConfig.RingSize = 15

	if cloned.BucketCount == 128 ||
		cloned.SessionConfig.WriteLoopSleepDuration == 500*time.Microsecond ||
		cloned.SessionConfig.RingConfig.RingSize == 15 {
		t.Error("Modifying original should not affect clone")
	}
}

func TestConfigEdgeCases(t *testing.T) {
	t.Run("NilSessionConfig", func(t *testing.T) {
		config := &Config{
			BucketCount:       32,
			HeartbeatInterval: 5 * time.Second,
			HeartbeatTimeout:  50 * time.Millisecond,
			SessionConfig:     nil,
		}

		if err := config.Validate(); err != nil {
			t.Fatal(err)
		}
		if config.SessionConfig == nil || config.SessionConfig.RingConfig == nil {
			t.Fatal("Validate left a nil SessionConfig or RingConfig")
		}
		if config.SessionConfig.RingConfig.RingSize <= 0 || config.SessionConfig.WriteStallLimit <= 0 {
			t.Errorf("defaults not applied: %+v", config.SessionConfig)
		}
	})

	t.Run("NilRingConfig", func(t *testing.T) {
		config := &Config{
			BucketCount:       32,
			HeartbeatInterval: 5 * time.Second,
			HeartbeatTimeout:  50 * time.Millisecond,
			SessionConfig: &SessionConfig{
				WriteLoopSleepDuration: 100 * time.Microsecond,
				RingConfig:             nil,
			},
		}

		if err := config.Validate(); err != nil {
			t.Fatal(err)
		}
		if config.SessionConfig.RingConfig == nil {
			t.Fatal("Validate left a nil RingConfig")
		}
		if config.SessionConfig.WriteLoopSleepDuration != 100*time.Microsecond {
			t.Errorf("existing SessionConfig field was overwritten: %v", config.SessionConfig.WriteLoopSleepDuration)
		}
	})

	t.Run("ExtremeBucketCounts", func(t *testing.T) {
		// Test multiple power-of-2 values
		validCounts := []int{1, 2, 4, 8, 16, 32, 64, 128, 256, 512, 1024}
		for _, count := range validCounts {
			config := DefaultConfig()
			config.BucketCount = count

			if err := config.Validate(); err != nil {
				t.Errorf("Bucket count %d should be valid, got error: %v", count, err)
			}
		}

		// Test some invalid values that should be corrected
		invalidCounts := []struct {
			input  int
			output int
		}{
			{3, 4},
			{5, 8},
			{7, 8},
			{9, 16},
			{15, 16},
			{17, 32},
		}
		for _, testCase := range invalidCounts {
			config := DefaultConfig()
			config.BucketCount = testCase.input

			if err := config.Validate(); err != nil {
				t.Errorf("Expected no error for count %d, got %v", testCase.input, err)
			}
			if config.BucketCount != testCase.output {
				t.Errorf("Expected count %d to be corrected to %d, got %d", testCase.input, testCase.output, config.BucketCount)
			}
		}
	})
}

func TestNextPowerOfTwo(t *testing.T) {
	for _, tc := range []struct{ in, want int }{
		{-1, 1}, {0, 1}, {1, 1}, {2, 2}, {3, 4}, {31, 32}, {32, 32}, {33, 64}, {64, 64},
	} {
		if got := nextPowerOfTwo(tc.in); got != tc.want {
			t.Errorf("nextPowerOfTwo(%d) = %d, want %d", tc.in, got, tc.want)
		}
	}
}
