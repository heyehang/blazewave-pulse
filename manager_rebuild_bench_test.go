package blazewavepulse

import (
	"fmt"
	"strconv"
	"testing"
)

func prefillManager(n int) *manager {
	sm := newManager(DefaultBuckets)
	for i := 0; i < n; i++ {
		k := strconv.Itoa(i)
		sm.Put(k, &Session{key: k})
	}
	sm.sessions()
	return sm
}

// BenchmarkManagerChurn is one connect plus one disconnect with no broadcast in between.
func BenchmarkManagerChurn(b *testing.B) {
	for _, n := range []int{10_000, 100_000, 500_000} {
		b.Run(fmt.Sprintf("sessions_%d", n), func(b *testing.B) {
			sm := prefillManager(n)
			churn := &Session{key: "churn"}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				sm.Put(churn.key, churn)
				sm.Delete(churn.key)
			}
		})
	}
}

// BenchmarkManagerSnapshotAfterChurn is the cost a broadcast pays when sessions changed since the last one.
func BenchmarkManagerSnapshotAfterChurn(b *testing.B) {
	for _, n := range []int{10_000, 100_000, 500_000} {
		b.Run(fmt.Sprintf("sessions_%d", n), func(b *testing.B) {
			sm := prefillManager(n)
			churn := &Session{key: "churn"}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				sm.Put(churn.key, churn)
				sm.Delete(churn.key)
				_ = sm.sessions()
			}
		})
	}
}
