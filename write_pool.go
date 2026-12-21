package blazewavepulse

import (
	"runtime"
	"sync"
	"sync/atomic"
	"time"
)

const minWriteQueue = 16384

// outboundEngine owns write workers, the slow-write watch, and the session
// submit path for one BlazeWavePulse instance.
type outboundEngine struct {
	main     *writePool
	slow     *writePool
	stopOnce sync.Once
	stopped  atomic.Bool
	inFlight atomic.Int32
	watchMu  sync.Mutex
	watching bool
	stopCh   chan struct{}
	wg       sync.WaitGroup
}

var fallbackEngine = newOutboundEngine()

func newOutboundEngine() *outboundEngine {
	e := &outboundEngine{
		main:   &writePool{},
		slow:   &writePool{workers: 8},
		stopCh: make(chan struct{}),
	}
	e.main.engine = e
	e.slow.engine = e
	return e
}

func (e *outboundEngine) start() {
	if e == nil || e.stopped.Load() {
		return
	}
	e.main.start()
	e.slow.start()
}

func (e *outboundEngine) stop() {
	if e == nil {
		return
	}
	e.stopOnce.Do(func() {
		e.stopped.Store(true)
		close(e.stopCh)
		e.main.stop()
		e.slow.stop()
		e.wg.Wait()
	})
}

func (e *outboundEngine) submit(session *Session) {
	if e == nil || e.stopped.Load() {
		return
	}
	if session.slow.Load() {
		e.slow.submit(session)
		return
	}
	e.main.submit(session)
}

func (e *outboundEngine) beginWrite(session *Session) {
	session.writeStarted.Store(time.Now().UnixNano())
	if e.inFlight.Add(1) == 1 {
		e.startWatch()
	}
}

func (e *outboundEngine) endWrite(session *Session) {
	session.writeStarted.Store(0)
	e.inFlight.Add(-1)
}

func (e *outboundEngine) startWatch() {
	e.watchMu.Lock()
	defer e.watchMu.Unlock()
	if e.watching || e.stopped.Load() {
		return
	}
	e.watching = true
	e.wg.Add(1)
	go e.watchSlowWrites()
}

func (e *outboundEngine) watchSlowWrites() {
	defer e.wg.Done()
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-e.stopCh:
			e.watchMu.Lock()
			e.watching = false
			e.watchMu.Unlock()
			return
		case <-ticker.C:
			if e.inFlight.Load() == 0 {
				e.watchMu.Lock()
				e.watching = false
				e.watchMu.Unlock()
				return
			}
			now := time.Now().UnixNano()
			scanWritePool(e.main, now)
			scanWritePool(e.slow, now)
		}
	}
}

// writePool drains session rings on a fixed set of workers.
// Idle sessions do not keep a goroutine of their own.
type writePool struct {
	once  sync.Once
	ready atomic.Bool // set after start fills queue and current

	stopOnce       sync.Once
	workers        int
	queue          chan *Session
	overflowMu     sync.Mutex
	overflow       []*Session
	overflowNotify chan struct{}
	current        []atomic.Pointer[Session]
	engine         *outboundEngine
	wg             sync.WaitGroup
}

func writeWorkerCount() int {
	n := runtime.GOMAXPROCS(0) * 16
	if n < 64 {
		n = 64
	}
	if n > 256 {
		n = 256
	}
	return n
}

func (p *writePool) start() {
	p.once.Do(func() {
		n := p.workers
		if n <= 0 {
			n = writeWorkerCount()
		}
		p.workers = n
		q := n * 8
		if q < minWriteQueue {
			q = minWriteQueue
		}
		p.queue = make(chan *Session, q)
		p.overflowNotify = make(chan struct{}, 1)
		p.current = make([]atomic.Pointer[Session], n)
		p.wg.Add(n + 1)
		for i := 0; i < n; i++ {
			go p.worker(i)
		}
		go p.drainOverflow()
		p.ready.Store(true)
	})
}

func (p *writePool) stop() {
	p.stopOnce.Do(func() {
		if p.queue == nil {
			return
		}
		close(p.overflowNotify)
		close(p.queue)
		p.wg.Wait()
	})
}

func (p *writePool) worker(id int) {
	defer p.wg.Done()
	var scratch writeScratch
	for session := range p.queue {
		p.current[id].Store(session)
		if session.slow.Load() && p.engine != nil && p != p.engine.slow {
			p.current[id].Store(nil)
			p.engine.slow.submit(session)
			continue
		}
		session.runQueuedWrites(&scratch)
		p.current[id].Store(nil)
	}
}

func scanWritePool(p *writePool, now int64) {
	if !p.ready.Load() {
		return
	}
	for i := range p.current {
		session := p.current[i].Load()
		if session == nil {
			continue
		}
		started := session.writeStarted.Load()
		if started > 0 && now-started > int64(slowWriteAfter) {
			session.slow.Store(true)
			session.armWriteDeadline()
		}
	}
}

func (p *writePool) drainOverflow() {
	defer p.wg.Done()
	for range p.overflowNotify {
		for {
			p.overflowMu.Lock()
			if len(p.overflow) == 0 {
				p.overflowMu.Unlock()
				break
			}
			session := p.overflow[0]
			p.overflow[0] = nil
			p.overflow = p.overflow[1:]
			p.overflowMu.Unlock()
			select {
			case p.queue <- session:
			default:
				p.overflowMu.Lock()
				p.overflow = append(p.overflow, session)
				p.overflowMu.Unlock()
				time.Sleep(time.Millisecond)
			}
		}
		if p.engine != nil && p.engine.stopped.Load() {
			return
		}
	}
}

func (p *writePool) queued() (queue, overflow int) {
	if p == nil {
		return 0, 0
	}
	if p.ready.Load() {
		queue = len(p.queue)
	}
	p.overflowMu.Lock()
	overflow = len(p.overflow)
	p.overflowMu.Unlock()
	return queue, overflow
}

func (p *writePool) submit(session *Session) {
	p.start()
	if p.engine != nil && p.engine.stopped.Load() {
		return
	}
	select {
	case p.queue <- session:
	default:
		p.overflowMu.Lock()
		p.overflow = append(p.overflow, session)
		p.overflowMu.Unlock()
		select {
		case p.overflowNotify <- struct{}{}:
		default:
		}
	}
}
