package blazewavepulse

import "sync"

// Ring is a locked circular queue of encoded outbound frames.
// Session producers are already serialized; the consumer copies a batch
// under the same lock and writes after unlocking.
type Ring struct {
	mu      sync.Mutex
	data    []outFrame
	rp      int
	wp      int
	num     int
	mask    int
	initNum int
	maxNum  int
	pool    *ringSlotPool
	grows   uint64
}

// NewRing new a ring buffer with a fixed capacity.
func NewRing(num int) *Ring {
	r := new(Ring)
	r.Init(num)
	return r
}

// NewGrowingRing returns a ring that starts at num slots and doubles up to max.
// Slot arrays come from the process-held free list.
func NewGrowingRing(num, max int) *Ring {
	start := normalizeRingSlots(num)
	limit := normalizeRingSlots(max)
	if limit < start {
		limit = start
	}
	r := &Ring{
		initNum: start,
		maxNum:  limit,
		pool:    defaultRingSlots,
	}
	r.useBuf(defaultRingSlots.Get(start))
	return r
}

// Init init ring.
func (r *Ring) Init(num int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.releaseLocked()
	if num < 1 {
		num = 1
	}
	n := normalizeRingSlots(num)
	r.pool = nil
	r.initNum = n
	r.maxNum = n
	r.useBuf(make([]outFrame, n))
}

func (r *Ring) useBuf(buf []outFrame) {
	r.data = buf
	r.num = len(buf)
	r.mask = r.num - 1
	r.rp = 0
	r.wp = 0
}

func (r *Ring) sizeLocked() int {
	return r.wp - r.rp
}

// Push queues one encoded frame. The caller transfers its ref to the ring.
// grew is true when this push doubled the slot array.
func (r *Ring) Push(frame outFrame) (grew bool, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.data == nil {
		return false, ErrRingNil
	}
	if r.sizeLocked() >= r.num {
		if !r.growLocked() {
			return false, ErrRingFull
		}
		grew = true
	}
	r.data[r.wp&r.mask] = frame
	r.wp++
	return grew, nil
}

// take copies up to len(dst) frames and advances the read index.
func (r *Ring) take(dst []outFrame) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	bytes := 0
	for n < len(dst) && r.sizeLocked() > 0 {
		frame := r.data[r.rp&r.mask]
		if n > 0 && bytes+int(frame.n) > maxCoalesceBytes {
			break
		}
		dst[n] = frame
		r.data[r.rp&r.mask] = outFrame{}
		r.rp++
		bytes += int(frame.n)
		n++
	}
	if r.sizeLocked() == 0 {
		r.shrinkLocked()
	}
	return n
}

// Reset reset ring.
func (r *Ring) Reset() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.dropQueuedLocked()
	r.rp = 0
	r.wp = 0
}

// Size returns the current number of messages in the ring
func (r *Ring) Size() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.sizeLocked()
}

// Capacity returns the current capacity of the ring
func (r *Ring) Capacity() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.num
}

// Grows returns how many times this ring doubled.
func (r *Ring) Grows() uint64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.grows
}

// Release returns queued frames and the slot array to the process-held pools.
func (r *Ring) Release() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.releaseLocked()
}

func (r *Ring) growLocked() bool {
	if r.pool == nil || r.num >= r.maxNum {
		return false
	}
	next := r.num << 1
	if next > r.maxNum {
		next = r.maxNum
	}
	if next <= r.num {
		return false
	}
	buf := r.pool.Get(next)
	size := r.sizeLocked()
	for i := 0; i < size; i++ {
		buf[i] = r.data[(r.rp+i)&r.mask]
	}
	old := r.data
	r.data = buf
	r.num = next
	r.mask = next - 1
	r.rp = 0
	r.wp = size
	r.grows++
	r.pool.Put(old)
	return true
}

func (r *Ring) shrinkLocked() {
	if r.pool == nil || r.num <= r.initNum || r.sizeLocked() != 0 {
		return
	}
	old := r.data
	r.useBuf(r.pool.Get(r.initNum))
	r.pool.Put(old)
}

func (r *Ring) dropQueuedLocked() {
	if r.data == nil {
		return
	}
	for i := r.rp; i < r.wp; i++ {
		releaseRef(r.data[i&r.mask].buf)
		r.data[i&r.mask] = outFrame{}
	}
}

func (r *Ring) releaseLocked() {
	r.dropQueuedLocked()
	if r.pool != nil && r.data != nil {
		r.pool.Put(r.data)
	}
	r.data = nil
	r.num = 0
	r.mask = 0
	r.rp = 0
	r.wp = 0
}
