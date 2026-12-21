package blazewavepulse

import (
	"sync"
	"sync/atomic"
)

// Process-held free lists. Unlike sync.Pool, a GC cycle does not drop these
// buffers, so the next burst can borrow the same arrays.

const (
	minRingSlots = 1
	maxRingSlots = 1 << 16
	bodyClasses  = 12 // 64B .. 128KiB
	minBodyClass = 64
)

type ringSlotPool struct {
	mu   sync.Mutex
	free map[int][][]outFrame
	gets atomic.Uint64
	puts atomic.Uint64
	news atomic.Uint64
}

var defaultRingSlots = newRingSlotPool()

func newRingSlotPool() *ringSlotPool {
	return &ringSlotPool{free: make(map[int][][]outFrame)}
}

func (p *ringSlotPool) Get(n int) []outFrame {
	n = normalizeRingSlots(n)
	p.gets.Add(1)
	p.mu.Lock()
	stack := p.free[n]
	if len(stack) > 0 {
		buf := stack[len(stack)-1]
		p.free[n] = stack[:len(stack)-1]
		p.mu.Unlock()
		clear(buf)
		return buf
	}
	p.mu.Unlock()
	p.news.Add(1)
	return make([]outFrame, n)
}

func (p *ringSlotPool) Put(buf []outFrame) {
	if len(buf) == 0 {
		return
	}
	n := normalizeRingSlots(len(buf))
	if n != len(buf) {
		return
	}
	clear(buf)
	p.puts.Add(1)
	p.mu.Lock()
	p.free[n] = append(p.free[n], buf)
	p.mu.Unlock()
}

func (p *ringSlotPool) idle(n int) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.free[n])
}

// refBuf is a refcounted outbound buffer. Holders share the same object.
type refBuf struct {
	alloc []byte
	refs  atomic.Int32
	class int8
}

type bufPool struct {
	mu   sync.Mutex
	free [bodyClasses][]*refBuf
	news atomic.Uint64
	puts atomic.Uint64
}

var defaultBufs = &bufPool{}

func bodyClass(n int) int {
	if n <= minBodyClass {
		return 0
	}
	class := 0
	size := minBodyClass
	for size < n && class < bodyClasses-1 {
		size <<= 1
		class++
	}
	return class
}

func bodyClassSize(class int) int {
	return minBodyClass << class
}

func (p *bufPool) acquire(n int) *refBuf {
	if n <= 0 {
		return nil
	}
	class := bodyClass(n)
	size := bodyClassSize(class)
	if n > size {
		p.news.Add(1)
		buf := &refBuf{alloc: make([]byte, n), class: -1}
		buf.refs.Store(1)
		return buf
	}
	var buf *refBuf
	p.mu.Lock()
	stack := p.free[class]
	if len(stack) > 0 {
		buf = stack[len(stack)-1]
		p.free[class] = stack[:len(stack)-1]
		p.mu.Unlock()
	} else {
		p.mu.Unlock()
		p.news.Add(1)
		buf = &refBuf{alloc: make([]byte, size), class: int8(class)}
	}
	buf.refs.Store(1)
	return buf
}

func retainRef(buf *refBuf) {
	if buf != nil {
		buf.refs.Add(1)
	}
}

func releaseRef(buf *refBuf) {
	if buf == nil {
		return
	}
	if buf.refs.Add(-1) != 0 {
		return
	}
	if buf.class < 0 {
		return
	}
	defaultBufs.puts.Add(1)
	defaultBufs.mu.Lock()
	defaultBufs.free[buf.class] = append(defaultBufs.free[buf.class], buf)
	defaultBufs.mu.Unlock()
}

func bufPoolNews() uint64 {
	return defaultBufs.news.Load()
}

func (p *bufPool) idle(class int) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.free[class])
}

func (b *refBuf) bytes(n int) []byte {
	if b == nil {
		return nil
	}
	return b.alloc[:n]
}

type sessionSlicePool struct {
	mu   sync.Mutex
	free map[int][][]*Session
}

var defaultSessionSlices = &sessionSlicePool{free: make(map[int][][]*Session)}

func borrowSessionSlice(n int) []*Session {
	if n <= 0 {
		return nil
	}
	capHint := n
	if capHint < 8 {
		capHint = 8
	}
	bucket := nextPowerOfTwo(capHint)
	defaultSessionSlices.mu.Lock()
	stack := defaultSessionSlices.free[bucket]
	if len(stack) > 0 {
		s := stack[len(stack)-1]
		defaultSessionSlices.free[bucket] = stack[:len(stack)-1]
		defaultSessionSlices.mu.Unlock()
		return s[:0]
	}
	defaultSessionSlices.mu.Unlock()
	return make([]*Session, 0, bucket)
}

func releaseSessionSlice(sessions []*Session) {
	if cap(sessions) == 0 {
		return
	}
	for i := range sessions {
		sessions[i] = nil
	}
	bucket := nextPowerOfTwo(cap(sessions))
	if bucket != cap(sessions) {
		return
	}
	defaultSessionSlices.mu.Lock()
	defaultSessionSlices.free[bucket] = append(defaultSessionSlices.free[bucket], sessions[:0])
	defaultSessionSlices.mu.Unlock()
}

func normalizeRingSlots(n int) int {
	if n < minRingSlots {
		n = minRingSlots
	}
	if n&(n-1) != 0 {
		n = nextPowerOfTwo(n)
	}
	if n > maxRingSlots {
		n = maxRingSlots
	}
	return n
}
