//go:build load

package blazewavepulse

import "time"

func init() {
	loadTiming.Store(true)
}

// TakeOutboundWindow returns server-side outbound timing and per-broadcast
// drain times recorded since the previous call, then starts a new window.
// gap splits broadcasts; half the broadcast period works. Load builds only,
// for external benchmark drivers such as cmd/pulse-bench.
func TakeOutboundWindow(gap time.Duration) (OutboundTiming, []time.Duration) {
	drains, timing := takeOutboundWindow(gap)
	return timing, drains
}

// FoldOutboundSpans returns drain times of broadcasts enqueued before cutoff
// (UnixNano) and drops their spans; call it about once a second in long runs
// so the span buffer stays small. Load builds only.
func FoldOutboundSpans(gap time.Duration, cutoff int64) []time.Duration {
	return foldOutboundSpans(gap, cutoff)
}

// SetOutboundSampleEvery keeps one raw latency sample in n (n <= 1 keeps all).
// Percentiles come from the kept samples. Load builds only.
func SetOutboundSampleEvery(n int) {
	timingSampleEvery.Store(int64(n))
}
