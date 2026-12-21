package blazewavepulse

import (
	"testing"
	"time"
)

func TestLatencyHistPercentiles(t *testing.T) {
	var h latencyHist
	for i := 0; i < 100; i++ {
		h.observe(time.Duration(i+1) * time.Millisecond)
	}
	p50, p99, max, n := h.snapshot()
	if n != 100 {
		t.Fatalf("n = %d", n)
	}
	if p50 <= 0 || p99 < p50 || max < p99 {
		t.Fatalf("p50=%s p99=%s max=%s", p50, p99, max)
	}
}

func TestOutboundDrainsGroupsBroadcasts(t *testing.T) {
	prev := loadTiming.Load()
	loadTiming.Store(true)
	defer func() {
		loadTiming.Store(prev)
		resetOutboundTiming()
	}()
	resetOutboundTiming()
	base := time.Unix(100, 0)
	ms := func(n int) time.Time { return base.Add(time.Duration(n) * time.Millisecond) }
	// broadcast one: enqueued 0..1ms, last write ends at 6ms
	observeOutbound(ms(0).UnixNano(), ms(1), ms(3))
	observeOutbound(ms(1).UnixNano(), ms(2), ms(6))
	// broadcast two, 20ms later: drain 2ms
	observeOutbound(ms(20).UnixNano(), ms(20), ms(22))
	drains := outboundDrains(10 * time.Millisecond)
	if len(drains) != 2 || drains[0] != 6*time.Millisecond || drains[1] != 2*time.Millisecond {
		t.Fatalf("drains = %v", drains)
	}
}

func TestFoldOutboundSpansKeepsOpenBroadcasts(t *testing.T) {
	prev := loadTiming.Load()
	loadTiming.Store(true)
	defer func() {
		loadTiming.Store(prev)
		resetOutboundTiming()
	}()
	resetOutboundTiming()
	base := time.Unix(100, 0)
	ms := func(n int) time.Time { return base.Add(time.Duration(n) * time.Millisecond) }
	observeOutbound(ms(0).UnixNano(), ms(1), ms(4))
	observeOutbound(ms(1).UnixNano(), ms(2), ms(5))
	observeOutbound(ms(20).UnixNano(), ms(20), ms(23))
	observeOutbound(ms(21).UnixNano(), ms(22), ms(26))
	observeOutbound(ms(40).UnixNano(), ms(40), ms(42))

	folded := foldOutboundSpans(10*time.Millisecond, ms(30).UnixNano())
	if len(folded) != 1 || folded[0] != 5*time.Millisecond {
		t.Fatalf("folded = %v, want [5ms]", folded)
	}
	rest := outboundDrains(10 * time.Millisecond)
	if len(rest) != 2 || rest[0] != 6*time.Millisecond || rest[1] != 2*time.Millisecond {
		t.Fatalf("rest = %v, want [6ms 2ms]", rest)
	}
}
