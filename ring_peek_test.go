package blazewavepulse

// Peek returns the frame at offset without advancing. Tests use this to
// inspect queued frames; production code only takes batches.
func (r *Ring) Peek(offset int) (outFrame, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if offset < 0 || offset >= r.sizeLocked() {
		return outFrame{}, ErrRingEmpty
	}
	return r.data[(r.rp+offset)&r.mask], nil
}
