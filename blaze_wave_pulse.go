package blazewavepulse

import (
	"context"
	"errors"
	"net/http"
	"runtime"
	"sync"
	"sync/atomic"

	"github.com/heyehang/blazewave/v2"
	"github.com/heyehang/blazewave/v2/core/pool"
)

// BlazeWavePulse represents the main pulse server
type BlazeWavePulse struct {
	server  *blazewave.Server
	manager *manager
	pool    *pool.RingPool
	config  *Config

	// ownsPool is set when New created pool, so Stop closes it.
	ownsPool bool

	loopIndex atomic.Int32

	handlerMu sync.Mutex
	handlers  atomic.Pointer[pulseHandlers]
	stats     *runtimeStats
	engine    *outboundEngine
}

// New creates a new BlazeWavePulse instance with default configuration
func New() *BlazeWavePulse {
	return NewBlazeWavePulse(nil)
}

// NewBlazeWavePulse creates a new BlazeWavePulse instance
// If config is provided, it will be used; otherwise default config is used
func NewBlazeWavePulse(config *Config, options ...BlazeWavePulseOption) *BlazeWavePulse {
	if config == nil {
		config = DefaultConfig()
	}

	bwp := &BlazeWavePulse{
		config: config,
	}

	for _, option := range options {
		option(bwp)
	}

	if err := bwp.config.Validate(); err != nil {
		panic(err) // Configuration errors should be caught during development
	}

	if bwp.server == nil {
		bwp.server = blazewave.NewServer(
			blazewave.WithServerHeartbeatInterval(bwp.config.HeartbeatInterval),
			blazewave.WithServerHeartbeatTimeout(bwp.config.HeartbeatTimeout),
		)
	}

	if bwp.manager == nil {
		bwp.manager = newManager(bwp.config.BucketCount)
	}

	if bwp.pool == nil {
		bwp.pool = pool.NewRingPool(pool.WithBufferSize(bwp.config.ReadBufferSize, 0))
		bwp.ownsPool = true
	}

	if bwp.stats == nil {
		bwp.stats = &runtimeStats{}
	}

	if bwp.engine == nil {
		bwp.engine = newOutboundEngine()
	}
	bwp.engine.start()

	bwp.bindServerEvents()

	return bwp
}

// BlazeWavePulseOption defines BlazeWavePulse configuration options
type BlazeWavePulseOption func(*BlazeWavePulse)

// WithBlazeWavePulseServer sets a custom server instance
func WithBlazeWavePulseServer(server *blazewave.Server) BlazeWavePulseOption {
	return func(bwp *BlazeWavePulse) {
		bwp.server = server
	}
}

// WithBlazeWavePulsePool sets the ring pool for dynamic pool selection
func WithBlazeWavePulsePool(pool *pool.RingPool) BlazeWavePulseOption {
	return func(bwp *BlazeWavePulse) {
		bwp.pool = pool
	}
}

// WithBlazeWavePulseManager sets a custom session manager
func WithBlazeWavePulseManager(sm *manager) BlazeWavePulseOption {
	return func(bwp *BlazeWavePulse) {
		bwp.manager = sm
	}
}

// HandleRequest handles incoming HTTP requests
func (bwp *BlazeWavePulse) HandleRequest(w http.ResponseWriter, r *http.Request) error {
	return bwp.HandleRequestWithProperties(w, r, map[string]struct{}{}, map[string]any{})
}

// HandleRequestWithProperties handles incoming HTTP requests with properties
func (bwp *BlazeWavePulse) HandleRequestWithProperties(w http.ResponseWriter, r *http.Request, tags map[string]struct{}, metaData map[string]any) error {
	loopIdx := bwp.nextLoopIndex()
	pools := &blazewave.DynamicPools{
		ReaderPool: bwp.pool.Reader(loopIdx),
		WriterPool: bwp.pool.Writer(loopIdx),
	}
	if bwp.config.HeartbeatInterval > 0 {
		// Assign only here: a nil *timer.Timer would make a non-nil interface.
		pools.HeartbeatTimer = bwp.pool.Timer(loopIdx)
	}

	// Bind the session before the read loop starts so the first frames and an
	// immediate disconnect both find it.
	var session *Session
	req := r
	if bwp.config.DiscardRequest {
		req = nil
	}
	pools.Init = func(conn *blazewave.Conn) {
		session = newSessionWithConfig(&blazewaveConnAdapter{conn}, req, tags, metaData, bwp.config.SessionConfig, bwp.stats, bwp.engine)
		conn.Metadata.Set(sessionKey, session.key)
		bwp.manager.Put(session.key, session)
	}

	if _, err := bwp.server.AcceptWithPools(w, r, pools); err != nil {
		return err
	}

	// Trigger OnConnect handlers after the session is bound to the connection
	if err := bwp.dispatchConnect(r.Context(), session); err != nil {
		// If OnConnect handler returns an error, clean up resources
		bwp.manager.Delete(session.key)
		session.Close()
		return err
	}

	return nil
}

// nextLoopIndex advances the loop index and returns the shard to use.
func (bwp *BlazeWavePulse) nextLoopIndex() int {
	return int(bwp.loopIndex.Add(1) - 1)
}

// Broadcast copies the body once and queues that slice on every session.
func (bwp *BlazeWavePulse) Broadcast(ctx context.Context, proto *Proto) error {
	return bwp.broadcastMatch(ctx, proto, func(*Session) bool { return true })
}

const serialBroadcastLimit = 64

func (bwp *BlazeWavePulse) broadcastMatch(ctx context.Context, proto *Proto, match func(*Session) bool) error {
	if proto == nil {
		return ErrMessageNil
	}
	frame := encodeBroadcastFrame(proto.Version, proto.Operation, proto.Sequence, proto.Body)
	sessions := bwp.manager.sessions()
	err := bwp.enqueueSessions(sessions, frame, match)
	releaseRef(frame.buf)
	return err
}

func (bwp *BlazeWavePulse) enqueueSessions(sessions []*Session, frame outFrame, match func(*Session) bool) error {
	enqueue := func(session *Session, errs *[]error) {
		if match != nil && !match(session) {
			return
		}
		if err := session.enqueueSharedFrame(frame); err != nil {
			*errs = append(*errs, err)
		}
	}

	var errs []error
	if len(sessions) <= serialBroadcastLimit {
		for _, session := range sessions {
			enqueue(session, &errs)
		}
		return errors.Join(errs...)
	}

	workers := runtime.GOMAXPROCS(0)
	if workers < 1 {
		workers = 1
	}
	if workers > len(sessions) {
		workers = len(sessions)
	}
	chunkErrs := make([][]error, workers)
	var wg sync.WaitGroup
	chunk := (len(sessions) + workers - 1) / workers
	for i := 0; i < workers; i++ {
		start := i * chunk
		if start >= len(sessions) {
			break
		}
		end := start + chunk
		if end > len(sessions) {
			end = len(sessions)
		}
		wg.Add(1)
		go func(i int, part []*Session) {
			defer wg.Done()
			local := chunkErrs[i][:0]
			for _, session := range part {
				enqueue(session, &local)
			}
			chunkErrs[i] = local
		}(i, sessions[start:end])
	}
	wg.Wait()
	for _, local := range chunkErrs {
		errs = append(errs, local...)
	}
	return errors.Join(errs...)
}

// BroadcastOthers sends a proto to all sessions except the one with the given key
func (bwp *BlazeWavePulse) BroadcastOthers(ctx context.Context, proto *Proto, excludeSessionKey string) error {
	if len(excludeSessionKey) <= 0 {
		return nil
	}

	return bwp.broadcastMatch(ctx, proto, func(session *Session) bool {
		return session.key != excludeSessionKey
	})
}

// SendToSessionKey sends a proto to the session with the given key
func (bwp *BlazeWavePulse) SendToSessionKey(ctx context.Context, sessionKey string, proto *Proto) error {
	if proto == nil {
		return ErrMessageNil
	}
	session, exists := bwp.manager.Get(sessionKey)
	if !exists {
		return nil
	}
	return session.SendBinary(ctx, proto.Version, proto.Operation, proto.Sequence, proto.Body)
}

// BroadcastToSessionKeys sends a proto to the sessions with the given keys
func (bwp *BlazeWavePulse) BroadcastToSessionKeys(ctx context.Context, proto *Proto, sessionKeys []string, tags ...string) error {
	if proto == nil {
		return ErrMessageNil
	}
	frame := encodeBroadcastFrame(proto.Version, proto.Operation, proto.Sequence, proto.Body)
	var errs []error
	for _, sessionKey := range sessionKeys {
		session, exists := bwp.manager.Get(sessionKey)
		if !exists {
			continue
		}
		if len(tags) > 0 {
			matched := false
			for _, tag := range tags {
				if _, exists := session.Tags()[tag]; exists {
					matched = true
					break
				}
			}
			if !matched {
				continue
			}
		}
		if err := session.enqueueSharedFrame(frame); err != nil {
			errs = append(errs, err)
		}
	}
	releaseRef(frame.buf)
	return errors.Join(errs...)
}

// BroadcastToSessionTags broadcasts a proto to sessions with specific tags
func (bwp *BlazeWavePulse) BroadcastToSessionTags(ctx context.Context, proto *Proto, tags ...string) error {
	if len(tags) <= 0 {
		return nil
	}
	if proto == nil {
		return ErrMessageNil
	}
	frame := encodeBroadcastFrame(proto.Version, proto.Operation, proto.Sequence, proto.Body)
	sessions := bwp.manager.taggedSessions(tags)
	err := bwp.enqueueSessions(sessions, frame, nil)
	releaseRef(frame.buf)
	return err
}

// GetSession retrieves a user session
func (bwp *BlazeWavePulse) GetSession(key string) (*Session, bool) {
	return bwp.manager.Get(key)
}

// RemoveSession removes a user session
func (bwp *BlazeWavePulse) CloseSession(key string) {
	session, exists := bwp.manager.Get(key)
	if !exists {
		return
	}

	bwp.manager.Delete(key)

	session.Close()
}

// CloseAllSessions closes all sessions
func (bwp *BlazeWavePulse) CloseAllSessions() {
	sessionMap := bwp.manager.GetAllSessions()
	for _, session := range sessionMap {

		bwp.manager.Delete(session.key)

		session.Close()
	}
}

// HasSession checks if a user session exists
func (bwp *BlazeWavePulse) HasSession(key string) bool {
	return bwp.manager.Exists(key)
}

// GetSessionCount returns the total number of active sessions
func (bwp *BlazeWavePulse) GetSessionCount() int {
	return bwp.manager.Count()
}

// GetSessionStats returns session statistics for each bucket
func (bwp *BlazeWavePulse) GetSessionStats() []int {
	return bwp.manager.GetBucketStats()
}

// GetAllKeys returns all active keys
func (bwp *BlazeWavePulse) GetAllKeys() []string {
	return bwp.manager.GetAllKeys()
}

// GetAllSessions returns all active sessions
func (bwp *BlazeWavePulse) GetAllSessions() map[string]*Session {
	return bwp.manager.GetAllSessions()
}

// ClearAllSessions closes and removes all sessions.
func (bwp *BlazeWavePulse) ClearAllSessions() {
	sessions := bwp.manager.GetAllSessions()
	bwp.manager.Clear()
	for _, session := range sessions {
		session.Close()
	}
}

// GetConfig returns the current configuration
func (bwp *BlazeWavePulse) GetConfig() *Config {
	return bwp.config.Clone()
}

// Stats counts sessions and failure signals on the outbound path.
type Stats struct {
	Sessions     int
	RingFull     uint64
	WriteErrors  uint64
	RingGrow     uint64
	WriteStalled uint64
}

type runtimeStats struct {
	ringFull     atomic.Uint64
	writeErrors  atomic.Uint64
	ringGrow     atomic.Uint64
	writeStalled atomic.Uint64
}

// Stats returns a snapshot of session and outbound error counters.
func (bwp *BlazeWavePulse) Stats() Stats {
	stats := Stats{Sessions: bwp.GetSessionCount()}
	if bwp.stats != nil {
		stats.RingFull = bwp.stats.ringFull.Load()
		stats.WriteErrors = bwp.stats.writeErrors.Load()
		stats.RingGrow = bwp.stats.ringGrow.Load()
		stats.WriteStalled = bwp.stats.writeStalled.Load()
	}
	return stats
}

// Stop closes every session and waits for write loops to return.
func (bwp *BlazeWavePulse) Stop() {
	sessions := bwp.manager.GetAllSessions()
	for _, session := range sessions {
		bwp.manager.Delete(session.key)
		session.Close()
	}
	for _, session := range sessions {
		session.waitExit()
	}
	if bwp.engine != nil {
		bwp.engine.stop()
	}
	if bwp.ownsPool && bwp.pool != nil {
		bwp.pool.Close()
	}
}
