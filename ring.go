package blazewavepulse

// Ring ring proto buffer.
type Ring struct {
	// read fields (first cache line)
	rp   uint64
	num  uint64
	mask uint64
	_    [40]byte // padding to 64 bytes (64 - 3*8 = 40)

	// write fields (second cache line)
	wp uint64
	_  [56]byte // padding to 64 bytes (64 - 1*8 = 56)

	// data slice (third cache line)
	data []Proto
}

// NewRing new a ring buffer.
func NewRing(num int) *Ring {
	r := new(Ring)
	r.init(uint64(num))
	return r
}

// Init init ring.
func (r *Ring) Init(num int) {
	r.init(uint64(num))
}

func (r *Ring) init(num uint64) {
	// 2^N
	if num&(num-1) != 0 {
		for num&(num-1) != 0 {
			num &= num - 1
		}
		num <<= 1
	}
	r.data = make([]Proto, num)
	r.num = num
	r.mask = r.num - 1
}

// Get get a proto from ring.
func (r *Ring) Get() (proto *Proto, err error) {
	if r.rp == r.wp {
		return nil, ErrRingEmpty
	}
	proto = &r.data[r.rp&r.mask]
	return
}

// GetAdv incr read index.
func (r *Ring) GetAdv() {
	r.rp++
}

// Set get a proto to write.
func (r *Ring) Set() (proto *Proto, err error) {
	if r.wp-r.rp >= r.num {
		return nil, ErrRingFull
	}
	proto = &r.data[r.wp&r.mask]
	return
}

// SetAdv incr write index.
func (r *Ring) SetAdv() {
	r.wp++
}

// Reset reset ring.
func (r *Ring) Reset() {
	r.rp = 0
	r.wp = 0
}

// Size returns the current number of messages in the ring
func (r *Ring) Size() int {
	return int(r.wp - r.rp)
}

// Capacity returns the maximum capacity of the ring
func (r *Ring) Capacity() int {
	return int(r.num)
}
