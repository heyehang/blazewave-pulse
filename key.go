package blazewavepulse

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"sync"
	"sync/atomic"
	"time"
)

var (
	sessionCounter int64
	machineID      []byte
	keyOnce        sync.Once
)

// generateSessionKey generates a unique session key
func generateSessionKey() string {
	keyOnce.Do(func() {
		machineID = make([]byte, 4)
		_, _ = rand.Read(machineID)
	})

	counter := atomic.AddInt64(&sessionCounter, 1)
	timestamp := time.Now().UnixNano()

	randomBytes := make([]byte, 4)
	_, _ = rand.Read(randomBytes)

	return fmt.Sprintf("%d-%s-%d-%s",
		timestamp,
		hex.EncodeToString(machineID),
		counter,
		hex.EncodeToString(randomBytes))
}
