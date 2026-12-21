package blazewavepulse

import (
	"sort"
	"sync"
	"sync/atomic"
	"time"
)

// loadTiming is off on the default path. The load build turns it on.
var loadTiming atomic.Bool

// timingSampleEvery keeps one raw latency sample in this many; long runs set
// it so raw samples stay bounded.
var timingSampleEvery atomic.Int64

const timingBuckets = 32 // 1us .. ~2000s in doubling buckets, index 0 is <1us

type latencyHist struct {
	counts  [timingBuckets + 1]atomic.Uint64
	maxNs   atomic.Int64
	sumNs   atomic.Int64
	n       atomic.Uint64
	mu      sync.Mutex
	samples []int64
}

type outboundSpan struct {
	queued, ended int64
}

type outboundTiming struct {
	queue latencyHist
	write latencyHist
	total latencyHist

	spanMu sync.Mutex
	spans  []outboundSpan
}

var serverTiming outboundTiming

func timingEnabled() bool {
	return loadTiming.Load()
}

func (h *latencyHist) observe(d time.Duration) {
	ns := d.Nanoseconds()
	if ns < 0 {
		ns = 0
	}
	seen := h.n.Add(1)
	h.sumNs.Add(ns)
	for {
		cur := h.maxNs.Load()
		if ns <= cur || h.maxNs.CompareAndSwap(cur, ns) {
			break
		}
	}
	h.counts[timingBucket(ns)].Add(1)
	if loadTiming.Load() && seen%uint64(max(timingSampleEvery.Load(), 1)) == 0 {
		h.mu.Lock()
		h.samples = append(h.samples, ns)
		h.mu.Unlock()
	}
}

func timingBucket(ns int64) int {
	if ns < 1000 {
		return 0
	}
	us := ns / 1000
	bucket := 1
	for us > 1 && bucket < timingBuckets {
		us >>= 1
		bucket++
	}
	return bucket
}

func (h *latencyHist) snapshot() (p50, p99, max time.Duration, n uint64) {
	n = h.n.Load()
	max = time.Duration(h.maxNs.Load())
	if n == 0 {
		return 0, 0, max, 0
	}
	if loadTiming.Load() {
		h.mu.Lock()
		samples := append([]int64(nil), h.samples...)
		h.mu.Unlock()
		if len(samples) > 0 {
			sort.Slice(samples, func(i, j int) bool { return samples[i] < samples[j] })
			n = uint64(len(samples))
			return time.Duration(samples[(n-1)*50/100]), time.Duration(samples[(n-1)*99/100]), time.Duration(samples[n-1]), n
		}
	}
	var seen uint64
	p50n := (n - 1) * 50 / 100
	p99n := (n - 1) * 99 / 100
	var got50, got99 bool
	for i := 0; i <= timingBuckets; i++ {
		seen += h.counts[i].Load()
		if !got50 && seen > p50n {
			p50 = bucketUpper(i)
			got50 = true
		}
		if !got99 && seen > p99n {
			p99 = bucketUpper(i)
			got99 = true
		}
	}
	return p50, p99, max, n
}

func bucketUpper(i int) time.Duration {
	if i <= 0 {
		return time.Microsecond
	}
	return time.Duration(1<<uint(i-1)) * time.Microsecond
}

// reset is safe against concurrent observe; a sample racing the reset may land
// in either window.
func (h *latencyHist) reset() {
	h.mu.Lock()
	h.samples = h.samples[:0]
	for i := range h.counts {
		h.counts[i].Store(0)
	}
	h.maxNs.Store(0)
	h.sumNs.Store(0)
	h.n.Store(0)
	h.mu.Unlock()
}

// takeOutboundWindow returns the timing and per-broadcast drains recorded
// since the last call and starts a new window, so long runs keep memory flat.
func takeOutboundWindow(gap time.Duration) ([]time.Duration, OutboundTiming) {
	timing := snapshotOutboundTiming()
	drains := outboundDrains(gap)
	serverTiming.queue.reset()
	serverTiming.write.reset()
	serverTiming.total.reset()
	serverTiming.spanMu.Lock()
	serverTiming.spans = serverTiming.spans[:0]
	serverTiming.spanMu.Unlock()
	return drains, timing
}

func resetOutboundTiming() {
	serverTiming = outboundTiming{}
}

func observeOutbound(queuedAt int64, writeStarted, writeEnded time.Time) {
	if queuedAt <= 0 || !timingEnabled() {
		return
	}
	queued := time.Unix(0, queuedAt)
	serverTiming.queue.observe(writeStarted.Sub(queued))
	serverTiming.write.observe(writeEnded.Sub(writeStarted))
	serverTiming.total.observe(writeEnded.Sub(queued))
	serverTiming.spanMu.Lock()
	serverTiming.spans = append(serverTiming.spans, outboundSpan{queued: queuedAt, ended: writeEnded.UnixNano()})
	serverTiming.spanMu.Unlock()
}

// outboundDrains groups spans into broadcasts and returns, per broadcast, the
// time from the first enqueue to the last write end. queuedAt is stamped per
// session, so a new broadcast starts when enqueue times jump by more than gap.
func outboundDrains(gap time.Duration) []time.Duration {
	serverTiming.spanMu.Lock()
	spans := append([]outboundSpan(nil), serverTiming.spans...)
	serverTiming.spanMu.Unlock()
	sortSpans(spans)
	return groupDrains(spans, gap)
}

func sortSpans(spans []outboundSpan) {
	sort.Slice(spans, func(i, j int) bool { return spans[i].queued < spans[j].queued })
}

// groupDrains expects spans sorted by queued.
func groupDrains(spans []outboundSpan, gap time.Duration) []time.Duration {
	if len(spans) == 0 {
		return nil
	}
	var drains []time.Duration
	first, last, end := spans[0].queued, spans[0].queued, spans[0].ended
	for _, s := range spans[1:] {
		if s.queued-last > int64(gap) {
			drains = append(drains, time.Duration(end-first))
			first, end = s.queued, s.ended
		}
		last = s.queued
		if s.ended > end {
			end = s.ended
		}
	}
	return append(drains, time.Duration(end-first))
}

// foldOutboundSpans returns drains for the broadcasts enqueued before cutoff
// and drops their spans, so long runs keep the span buffer small. It assumes
// those broadcasts have finished; the split falls in a gap between
// broadcasts, never inside one. The buffer is swapped out so writers only
// wait for the swap, not the sort.
func foldOutboundSpans(gap time.Duration, cutoff int64) []time.Duration {
	serverTiming.spanMu.Lock()
	spans := serverTiming.spans
	serverTiming.spans = nil
	serverTiming.spanMu.Unlock()

	sortSpans(spans)
	split := 0
	for i := 0; i+1 < len(spans) && spans[i+1].queued < cutoff; i++ {
		if spans[i+1].queued-spans[i].queued > int64(gap) {
			split = i + 1
		}
	}
	drains := groupDrains(spans[:split], gap)

	rest := spans[split:]
	serverTiming.spanMu.Lock()
	serverTiming.spans = append(append(make([]outboundSpan, 0, len(rest)+len(serverTiming.spans)), rest...), serverTiming.spans...)
	serverTiming.spanMu.Unlock()
	return drains
}

// OutboundTiming is a snapshot of server-side queue, write, and total latency.
type OutboundTiming struct {
	QueueP50, QueueP99, QueueMax time.Duration
	WriteP50, WriteP99, WriteMax time.Duration
	TotalP50, TotalP99, TotalMax time.Duration
	Samples                      uint64
}

func snapshotOutboundTiming() OutboundTiming {
	qp50, qp99, qmax, n := serverTiming.queue.snapshot()
	wp50, wp99, wmax, _ := serverTiming.write.snapshot()
	tp50, tp99, tmax, _ := serverTiming.total.snapshot()
	return OutboundTiming{
		QueueP50: qp50, QueueP99: qp99, QueueMax: qmax,
		WriteP50: wp50, WriteP99: wp99, WriteMax: wmax,
		TotalP50: tp50, TotalP99: tp99, TotalMax: tmax,
		Samples: n,
	}
}
