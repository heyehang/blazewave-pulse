package blazewavepulse

import (
	"crypto/rand"
	"encoding/hex"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestGenerateSessionKey(t *testing.T) {
	t.Run("BasicFormat", func(t *testing.T) {
		key := generateSessionKey()

		if key == "" {
			t.Fatal("Generated key should not be empty")
		}

		// Check basic format: timestamp-machineID-counter-random
		parts := strings.Split(key, "-")
		if len(parts) != 4 {
			t.Fatalf("Expected 4 parts separated by '-', got %d parts: %s", len(parts), key)
		}

		// Validate timestamp (should be a valid int64)
		timestamp, err := strconv.ParseInt(parts[0], 10, 64)
		if err != nil {
			t.Errorf("Invalid timestamp format: %s", parts[0])
		}

		// Timestamp should be reasonable (within last few seconds)
		now := time.Now().UnixNano()
		if timestamp > now || timestamp < now-int64(5*time.Second) {
			t.Errorf("Timestamp seems unreasonable: %d (now: %d)", timestamp, now)
		}

		// Validate machine ID (should be 8 hex characters = 4 bytes)
		if len(parts[1]) != 8 {
			t.Errorf("Machine ID should be 8 hex characters, got %d: %s", len(parts[1]), parts[1])
		}

		// Check if machine ID is valid hex
		_, err = hex.DecodeString(parts[1])
		if err != nil {
			t.Errorf("Machine ID should be valid hex: %s", parts[1])
		}

		// Validate counter (should be a valid int64)
		counter, err := strconv.ParseInt(parts[2], 10, 64)
		if err != nil {
			t.Errorf("Invalid counter format: %s", parts[2])
		}

		if counter <= 0 {
			t.Errorf("Counter should be positive, got %d", counter)
		}

		// Validate random bytes (should be 8 hex characters = 4 bytes)
		if len(parts[3]) != 8 {
			t.Errorf("Random bytes should be 8 hex characters, got %d: %s", len(parts[3]), parts[3])
		}

		// Check if random bytes are valid hex
		_, err = hex.DecodeString(parts[3])
		if err != nil {
			t.Errorf("Random bytes should be valid hex: %s", parts[3])
		}
	})

	t.Run("Uniqueness", func(t *testing.T) {
		keys := make(map[string]bool)
		numKeys := 1000

		for i := 0; i < numKeys; i++ {
			key := generateSessionKey()
			if keys[key] {
				t.Fatalf("Duplicate key generated: %s", key)
			}
			keys[key] = true
		}

		if len(keys) != numKeys {
			t.Errorf("Expected %d unique keys, got %d", numKeys, len(keys))
		}
	})

	t.Run("CounterIncrement", func(t *testing.T) {
		// Reset counter for predictable testing
		initialCounter := atomic.LoadInt64(&sessionCounter)

		key1 := generateSessionKey()
		key2 := generateSessionKey()

		parts1 := strings.Split(key1, "-")
		parts2 := strings.Split(key2, "-")

		counter1, _ := strconv.ParseInt(parts1[2], 10, 64)
		counter2, _ := strconv.ParseInt(parts2[2], 10, 64)

		if counter2 != counter1+1 {
			t.Errorf("Expected counter to increment by 1, got %d -> %d", counter1, counter2)
		}

		// Verify the counter is actually incrementing globally
		finalCounter := atomic.LoadInt64(&sessionCounter)
		if finalCounter <= initialCounter {
			t.Errorf("Global counter should have incremented from %d to %d", initialCounter, finalCounter)
		}
	})

	t.Run("MachineIDConsistency", func(t *testing.T) {
		keys := make([]string, 10)
		for i := 0; i < 10; i++ {
			keys[i] = generateSessionKey()
		}

		// Extract machine IDs from all keys
		var machineIDs []string
		for _, key := range keys {
			parts := strings.Split(key, "-")
			machineIDs = append(machineIDs, parts[1])
		}

		// All machine IDs should be the same (since it's initialized once)
		firstMachineID := machineIDs[0]
		for i, machineID := range machineIDs {
			if machineID != firstMachineID {
				t.Errorf("Machine ID should be consistent across calls. Key %d has different machine ID: %s vs %s", i, machineID, firstMachineID)
			}
		}
	})

	t.Run("RandomnessInRandomBytes", func(t *testing.T) {
		keys := make([]string, 100)
		randomParts := make([]string, 100)

		for i := 0; i < 100; i++ {
			keys[i] = generateSessionKey()
			parts := strings.Split(keys[i], "-")
			randomParts[i] = parts[3]
		}

		// Check that not all random parts are the same
		allSame := true
		firstRandom := randomParts[0]
		for _, random := range randomParts[1:] {
			if random != firstRandom {
				allSame = false
				break
			}
		}

		if allSame {
			t.Error("Random bytes should vary between calls, but all are the same")
		}

		// Check that we have sufficient diversity (at least 90% should be unique)
		uniqueRandom := make(map[string]bool)
		for _, random := range randomParts {
			uniqueRandom[random] = true
		}

		uniqueCount := len(uniqueRandom)
		if float64(uniqueCount)/float64(len(randomParts)) < 0.9 {
			t.Errorf("Expected at least 90%% unique random parts, got %d/%d (%.2f%%)",
				uniqueCount, len(randomParts), float64(uniqueCount)/float64(len(randomParts))*100)
		}
	})

	t.Run("FormatRegex", func(t *testing.T) {
		// Define expected format using regex
		// Format: timestamp-8hexchars-counter-8hexchars
		pattern := `^\d+-[0-9a-f]{8}-\d+-[0-9a-f]{8}$`
		regex := regexp.MustCompile(pattern)

		for i := 0; i < 10; i++ {
			key := generateSessionKey()
			if !regex.MatchString(key) {
				t.Errorf("Key does not match expected format: %s", key)
			}
		}
	})
}

func TestGenerateSessionKeyConcurrency(t *testing.T) {
	t.Run("ConcurrentGeneration", func(t *testing.T) {
		var wg sync.WaitGroup
		numGoroutines := 100
		keysPerGoroutine := 10

		// Channel to collect all generated keys
		keysChan := make(chan string, numGoroutines*keysPerGoroutine)

		wg.Add(numGoroutines)

		// Start multiple goroutines generating keys concurrently
		for i := 0; i < numGoroutines; i++ {
			go func() {
				defer wg.Done()
				for j := 0; j < keysPerGoroutine; j++ {
					key := generateSessionKey()
					keysChan <- key
				}
			}()
		}

		wg.Wait()
		close(keysChan)

		// Collect all keys and check for uniqueness
		keys := make(map[string]bool)
		totalKeys := 0

		for key := range keysChan {
			if keys[key] {
				t.Fatalf("Duplicate key found in concurrent generation: %s", key)
			}
			keys[key] = true
			totalKeys++
		}

		expectedTotal := numGoroutines * keysPerGoroutine
		if totalKeys != expectedTotal {
			t.Errorf("Expected %d total keys, got %d", expectedTotal, totalKeys)
		}

		if len(keys) != expectedTotal {
			t.Errorf("Expected %d unique keys, got %d", expectedTotal, len(keys))
		}
	})

	t.Run("CounterConsistencyUnderConcurrency", func(t *testing.T) {
		var wg sync.WaitGroup
		numGoroutines := 50

		// Track initial counter value
		initialCounter := atomic.LoadInt64(&sessionCounter)

		wg.Add(numGoroutines)

		for i := 0; i < numGoroutines; i++ {
			go func() {
				defer wg.Done()
				generateSessionKey()
			}()
		}

		wg.Wait()

		// Check that counter has incremented by exactly the number of goroutines
		finalCounter := atomic.LoadInt64(&sessionCounter)
		expectedIncrement := int64(numGoroutines)
		actualIncrement := finalCounter - initialCounter

		if actualIncrement != expectedIncrement {
			t.Errorf("Expected counter to increment by %d, but it incremented by %d",
				expectedIncrement, actualIncrement)
		}
	})
}

func TestSessionKeyComponents(t *testing.T) {
	t.Run("TimestampPrecision", func(t *testing.T) {
		before := time.Now().UnixNano()
		key := generateSessionKey()
		after := time.Now().UnixNano()

		parts := strings.Split(key, "-")
		timestamp, _ := strconv.ParseInt(parts[0], 10, 64)

		if timestamp < before || timestamp > after {
			t.Errorf("Timestamp %d should be between %d and %d", timestamp, before, after)
		}
	})

	t.Run("MachineIDInitialization", func(t *testing.T) {
		// Reset machineID and keyOnce for testing (this is a bit hacky but necessary for testing)
		// We can't easily reset sync.Once, so we'll just verify behavior

		// Generate a key to ensure initialization
		key := generateSessionKey()
		parts := strings.Split(key, "-")
		machineIDHex := parts[1]

		// Verify machine ID is 4 bytes (8 hex chars)
		machineIDBytes, err := hex.DecodeString(machineIDHex)
		if err != nil {
			t.Fatalf("Failed to decode machine ID hex: %v", err)
		}

		if len(machineIDBytes) != 4 {
			t.Errorf("Machine ID should be 4 bytes, got %d", len(machineIDBytes))
		}
	})

	t.Run("RandomBytesVariability", func(t *testing.T) {
		// Generate multiple keys and extract random bytes
		randomBytes := make(map[string]int)
		numSamples := 1000

		for i := 0; i < numSamples; i++ {
			key := generateSessionKey()
			parts := strings.Split(key, "-")
			randomPart := parts[3]
			randomBytes[randomPart]++
		}

		// Check distribution - no single random value should dominate
		for randomHex, count := range randomBytes {
			percentage := float64(count) / float64(numSamples) * 100
			if percentage > 5.0 { // No single value should appear more than 5% of the time
				t.Errorf("Random bytes %s appeared %d times (%.2f%%), indicating poor randomness",
					randomHex, count, percentage)
			}
		}

		// Check that we have good diversity
		uniqueValues := len(randomBytes)
		expectedMinUnique := int(float64(numSamples) * 0.95) // Expect at least 95% unique values

		if uniqueValues < expectedMinUnique {
			t.Errorf("Expected at least %d unique random values, got %d",
				expectedMinUnique, uniqueValues)
		}
	})
}

func TestKeyFormatCompliance(t *testing.T) {
	t.Run("KeyLength", func(t *testing.T) {
		keys := make([]string, 100)
		for i := 0; i < 100; i++ {
			keys[i] = generateSessionKey()
		}

		// Check length consistency and reasonableness
		lengths := make(map[int]int)
		for _, key := range keys {
			lengths[len(key)]++
		}

		// Most keys should have similar length (within a small range due to variable timestamp/counter)
		if len(lengths) > 3 {
			t.Errorf("Key lengths vary too much: %v", lengths)
		}

		// Check that keys are not too short or too long
		for _, key := range keys {
			if len(key) < 20 {
				t.Errorf("Key too short: %s (length: %d)", key, len(key))
			}
			if len(key) > 100 {
				t.Errorf("Key too long: %s (length: %d)", key, len(key))
			}
		}
	})

	t.Run("NoSpecialCharacters", func(t *testing.T) {
		// Keys should only contain alphanumeric characters and hyphens
		validChars := regexp.MustCompile(`^[0-9a-f\-]+$`)

		for i := 0; i < 50; i++ {
			key := generateSessionKey()
			if !validChars.MatchString(key) {
				t.Errorf("Key contains invalid characters: %s", key)
			}
		}
	})

	t.Run("HyphenPositions", func(t *testing.T) {
		key := generateSessionKey()

		// Count hyphens
		hyphenCount := strings.Count(key, "-")
		if hyphenCount != 3 {
			t.Errorf("Expected exactly 3 hyphens, got %d in key: %s", hyphenCount, key)
		}

		// Check no consecutive hyphens
		if strings.Contains(key, "--") {
			t.Errorf("Key should not contain consecutive hyphens: %s", key)
		}

		// Check key doesn't start or end with hyphen
		if strings.HasPrefix(key, "-") || strings.HasSuffix(key, "-") {
			t.Errorf("Key should not start or end with hyphen: %s", key)
		}
	})
}

func BenchmarkGenerateSessionKey(b *testing.B) {
	b.Run("SingleThreaded", func(b *testing.B) {
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			generateSessionKey()
		}
	})

	b.Run("Concurrent", func(b *testing.B) {
		b.ResetTimer()
		b.RunParallel(func(pb *testing.PB) {
			for pb.Next() {
				generateSessionKey()
			}
		})
	})
}

func BenchmarkSessionKeyComponents(b *testing.B) {
	b.Run("TimestampGeneration", func(b *testing.B) {
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			_ = time.Now().UnixNano()
		}
	})

	b.Run("CounterIncrement", func(b *testing.B) {
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			atomic.AddInt64(&sessionCounter, 1)
		}
	})

	b.Run("RandomGeneration", func(b *testing.B) {
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			randomBytes := make([]byte, 4)
			_, _ = rand.Read(randomBytes)
		}
	})

	b.Run("HexEncoding", func(b *testing.B) {
		randomBytes := make([]byte, 4)
		_, _ = rand.Read(randomBytes)

		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			_ = hex.EncodeToString(randomBytes)
		}
	})
}

// Test helper functions
func resetCounterForTesting() {
	atomic.StoreInt64(&sessionCounter, 0)
}

func TestCounterReset(t *testing.T) {
	t.Run("CounterResetFunctionality", func(t *testing.T) {
		// Generate some keys to increment counter
		for i := 0; i < 5; i++ {
			generateSessionKey()
		}

		currentCounter := atomic.LoadInt64(&sessionCounter)
		if currentCounter == 0 {
			t.Skip("Counter is already 0, skipping reset test")
		}

		// Reset counter
		resetCounterForTesting()

		// Verify reset
		resetCounter := atomic.LoadInt64(&sessionCounter)
		if resetCounter != 0 {
			t.Errorf("Expected counter to be 0 after reset, got %d", resetCounter)
		}

		// Generate a new key and verify it starts from 1
		key := generateSessionKey()
		parts := strings.Split(key, "-")
		counter, _ := strconv.ParseInt(parts[2], 10, 64)

		if counter != 1 {
			t.Errorf("Expected first counter after reset to be 1, got %d", counter)
		}
	})
}
