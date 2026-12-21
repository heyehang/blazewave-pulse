package blazewavepulse

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"sync/atomic"
	"time"
)

const (
	writeIdle uint32 = iota
	writeQueued
	writeRunning
	writeClosed
)

type Session struct {
	metaData map[string]any
	rwmutex  sync.RWMutex

	tags map[string]struct{}

	request   *http.Request
	createdAt time.Time

	outbound *Ring

	key  string
	conn ConnInterface
	done chan struct{}

	sendMu    sync.Mutex
	closeOnce sync.Once
	connOnce  sync.Once
	exited    chan struct{}
	stats     *runtimeStats
	engine    *outboundEngine

	stallLimit    time.Duration
	writeStarted  atomic.Int64
	slow          atomic.Bool
	deadlineArmed atomic.Bool
	writeState    atomic.Uint32

	writeConfig *SessionConfig
	exitOnce    sync.Once

	frameWriter  frameWriter
	framesWriter framesWriter
	deadlineConn writeDeadlineConn
}

const slowWriteAfter = time.Second

type writeDeadlineConn interface {
	SetWriteDeadline(t time.Time) error
}

type frameWriter interface {
	WriteFrame(ctx context.Context, frame []byte) error
}

type framesWriter interface {
	WriteFrames(ctx context.Context, frames [][]byte) error
}

const (
	maxCoalesceFrames = 16
	maxCoalesceBytes  = 64 << 10
)

func newSessionWithConfig(conn ConnInterface, req *http.Request, tags map[string]struct{}, metaData map[string]any, config *SessionConfig, stats *runtimeStats, engine *outboundEngine) *Session {
	max := config.RingConfig.RingSize
	if config.RingConfig.MaxRingSize > max {
		max = config.RingConfig.MaxRingSize
	}
	return newSessionWithConfigAndInterfaces(conn, req, tags, metaData, config, NewGrowingRing(config.RingConfig.RingSize, max), stats, engine)
}

func newSessionWithConfigAndInterfaces(conn ConnInterface, req *http.Request, tags map[string]struct{}, metaData map[string]any, config *SessionConfig, ring *Ring, stats *runtimeStats, engine *outboundEngine) *Session {
	if metaData == nil {
		metaData = make(map[string]any)
	}

	if tags == nil {
		tags = make(map[string]struct{})
	}

	session := &Session{
		metaData: metaData,
		tags:     tags,

		request:   req,
		createdAt: time.Now(),

		outbound: ring,

		key:    generateSessionKey(),
		conn:   conn,
		done:   make(chan struct{}),
		exited: make(chan struct{}),
		stats:  stats,
		engine: engine,

		stallLimit:  config.WriteStallLimit,
		writeConfig: config,
	}
	session.bindConn(conn)
	return session
}

func (s *Session) bindConn(conn ConnInterface) {
	if fw, ok := conn.(frameWriter); ok {
		s.frameWriter = fw
	}
	if fw, ok := conn.(framesWriter); ok {
		s.framesWriter = fw
	}
	if d, ok := conn.(writeDeadlineConn); ok {
		s.deadlineConn = d
	}
}

// SendBinary copies body and queues it. The caller may reuse body after return.
func (s *Session) SendBinary(ctx context.Context, version, operation, sequence int32, body []byte) error {
	frame := encodeBroadcastFrame(version, operation, sequence, body)
	if err := s.enqueueFrame(frame); err != nil {
		releaseRef(frame.buf)
		return err
	}
	return nil
}

func (s *Session) enqueueSharedFrame(frame outFrame) error {
	retainRef(frame.buf)
	if err := s.enqueueFrame(frame); err != nil {
		releaseRef(frame.buf)
		return err
	}
	return nil
}

func (s *Session) enqueueShared(version, operation, sequence int32, body []byte) error {
	return s.SendBinary(context.Background(), version, operation, sequence, body)
}

func (s *Session) enqueue(version, operation, sequence int32, body []byte) error {
	return s.SendBinary(context.Background(), version, operation, sequence, body)
}

func (s *Session) enqueueFrame(frame outFrame) error {
	s.sendMu.Lock()
	defer s.sendMu.Unlock()

	if s.writeStalled() {
		if s.stats != nil {
			s.stats.writeStalled.Add(1)
		}
		s.Close()
		return ErrWriteStalled
	}
	if s.outbound == nil {
		return ErrRingNil
	}

	if timingEnabled() {
		frame.queuedAt = time.Now().UnixNano()
	}
	grew, err := s.outbound.Push(frame)
	if err != nil {
		if errors.Is(err, ErrRingFull) && s.stats != nil {
			s.stats.ringFull.Add(1)
		}
		return err
	}
	if grew && s.stats != nil {
		s.stats.ringGrow.Add(1)
	}
	s.wake()
	return nil
}

func (s *Session) writeStalled() bool {
	if s.stallLimit <= 0 {
		return false
	}
	started := s.writeStarted.Load()
	if started == 0 {
		return false
	}
	return time.Since(time.Unix(0, started)) > s.stallLimit
}

func (s *Session) recycleOutbound() {
	if s.outbound != nil {
		s.outbound.Release()
	}
}

func (s *Session) wake() {
	if s.conn == nil {
		return
	}
	if s.engine == nil {
		s.engine = fallbackEngine
		s.engine.start()
	}
	for {
		st := s.writeState.Load()
		if st == writeClosed || st == writeQueued || st == writeRunning {
			return
		}
		if s.writeState.CompareAndSwap(writeIdle, writeQueued) {
			s.engine.submit(s)
			return
		}
	}
}

// writeScratch is reused by one worker across sessions so batches stay off the heap.
type writeScratch struct {
	frames [maxCoalesceFrames]outFrame
	wires  [maxCoalesceFrames][]byte
}

func (s *Session) runQueuedWrites(scratch *writeScratch) {
	if !s.writeState.CompareAndSwap(writeQueued, writeRunning) {
		if s.writeState.Load() == writeClosed {
			s.finishExit()
		}
		return
	}
	s.drainWrites(scratch)
	select {
	case <-s.done:
		s.writeState.Store(writeClosed)
		s.finishExit()
		return
	default:
	}
	if s.writeState.CompareAndSwap(writeRunning, writeIdle) {
		if s.outbound != nil && s.outbound.Size() > 0 {
			s.wake()
		}
		return
	}
	s.writeState.Store(writeClosed)
	s.finishExit()
}

func (s *Session) drainWrites(ws *writeScratch) {
	if ws == nil {
		ws = new(writeScratch)
	}
	scratch := ws.frames[:]
	for {
		select {
		case <-s.done:
			return
		default:
		}
		n := 0
		if s.outbound != nil {
			n = s.outbound.take(scratch)
		}
		if n == 0 {
			return
		}
		started := time.Now()
		if s.engine != nil {
			s.engine.beginWrite(s)
		} else {
			s.writeStarted.Store(started.UnixNano())
		}
		queuedAt := scratch[0].queuedAt
		err := s.writeBatch(context.Background(), scratch[:n], ws.wires[:])
		observeOutbound(queuedAt, started, time.Now())
		if time.Since(started) > slowWriteAfter {
			s.slow.Store(true)
		} else {
			s.slow.Store(false)
		}
		if s.engine != nil {
			s.engine.endWrite(s)
		} else {
			s.writeStarted.Store(0)
		}
		if s.deadlineArmed.Load() {
			s.clearWriteDeadline()
		}
		for i := 0; i < n; i++ {
			releaseRef(scratch[i].buf)
		}
		clear(scratch[:n])
		if err != nil {
			if s.stats != nil {
				s.stats.writeErrors.Add(1)
			}
			s.Close()
			return
		}
		if s.slow.Load() {
			return
		}
	}
}

func (s *Session) armWriteDeadline() {
	if s.stallLimit <= 0 || s.deadlineConn == nil {
		return
	}
	s.deadlineArmed.Store(true)
	_ = s.deadlineConn.SetWriteDeadline(time.Now().Add(s.stallLimit))
}

func (s *Session) clearWriteDeadline() {
	if !s.deadlineArmed.Swap(false) {
		return
	}
	if s.deadlineConn != nil {
		_ = s.deadlineConn.SetWriteDeadline(time.Time{})
	}
}

func (s *Session) finishExit() {
	s.exitOnce.Do(func() {
		s.recycleOutbound()
		if s.exited != nil {
			close(s.exited)
		}
	})
}

func (s *Session) writeBatch(ctx context.Context, frames []outFrame, wires [][]byte) error {
	if len(frames) == 0 {
		return nil
	}
	if s.framesWriter != nil && len(frames) > 1 {
		if len(frames) > len(wires) {
			wires = make([][]byte, len(frames))
		} else {
			wires = wires[:len(frames)]
		}
		for i := range frames {
			wires[i] = frames[i].bytes()
		}
		err := s.framesWriter.WriteFrames(ctx, wires)
		clear(wires)
		return err
	}
	for i := range frames {
		if err := s.conn.WriteFrame(ctx, frames[i].bytes()); err != nil {
			return err
		}
	}
	return nil
}

func (s *Session) stopLoop() {
	s.closeOnce.Do(func() {
		close(s.done)
		prev := s.writeState.Swap(writeClosed)
		if prev == writeIdle {
			s.finishExit()
			return
		}
		if prev == writeQueued && s.engine != nil {
			s.engine.submit(s)
		}
	})
}

// Close closes the session and its connection. It is safe to call more than once.
func (s *Session) Close() {
	s.stopLoop()
	s.connOnce.Do(func() {
		if s.conn != nil {
			_ = s.conn.Close()
		}
	})
}

// release stops the write loop. It does not close the connection.
// Conn.close invokes the disconnect handler, and that handler must not call
// Conn.Close again or it deadlocks on Conn.closeOnce.
func (s *Session) release() {
	s.stopLoop()
}

func (s *Session) waitExit() {
	if s.exited == nil {
		return
	}
	<-s.exited
}

// Set is used to store a new key/value pair exclusively for this session.
// It also lazy initializes s.Keys if it was not used previously.
func (s *Session) Set(key string, value any) {
	s.rwmutex.Lock()
	defer s.rwmutex.Unlock()

	if s.metaData == nil {
		s.metaData = make(map[string]any)
	}

	s.metaData[key] = value
}

// Get returns the value for the given key, ie: (value, true).
// If the value does not exists it returns (nil, false)
func (s *Session) Get(key string) (value any, exists bool) {
	s.rwmutex.RLock()
	defer s.rwmutex.RUnlock()

	if s.metaData != nil {
		value, exists = s.metaData[key]
	}

	return
}

// MustGet returns the value for the given key if it exists, otherwise it panics.
func (s *Session) MustGet(key string) any {
	if value, exists := s.Get(key); exists {
		return value
	}

	panic("Key \"" + key + "\" does not exist")
}

// UnSet will delete the key and has no return value
func (s *Session) UnSet(key string) {
	s.rwmutex.Lock()
	defer s.rwmutex.Unlock()
	if s.metaData != nil {
		delete(s.metaData, key)
	}
}

// Key returns the session key
func (s *Session) Key() string {
	return s.key
}

// Tags returns the session tags
func (s *Session) Tags() map[string]struct{} {
	return s.tags
}

// Request returns the HTTP request
func (s *Session) Request() *http.Request {
	return s.request
}

// CreatedAt returns the session creation time
func (s *Session) CreatedAt() time.Time {
	return s.createdAt
}
