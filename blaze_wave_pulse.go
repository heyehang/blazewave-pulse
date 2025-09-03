package blazewavepulse

import (
	"context"
	"errors"
	"math"
	"net/http"
	"sync/atomic"

	"github.com/heyehang/blazewave"
	"github.com/heyehang/blazewave/core/pool"
)

// BlazeWavePulse represents the main pulse server
type BlazeWavePulse struct {
	server  *blazewave.Server
	manager *manager
	pool    *pool.RingPool
	config  *Config

	loopIndex atomic.Int32

	onConnectHandlers []func(ctx context.Context, session *Session) error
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
		bwp.pool = pool.NewRingPool()
	}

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
	loopIdx := int(bwp.loopIndex.Load())
	pools := &blazewave.DynamicPools{
		ReaderPool:     bwp.pool.Reader(loopIdx),
		WriterPool:     bwp.pool.Writer(loopIdx),
		HeartbeatTimer: bwp.pool.Timer(loopIdx),
	}

	bwp.nextLoopIndex()

	conn, err := bwp.server.AcceptWithPools(w, r, pools)
	if err != nil {
		return err
	}

	session := newSessionWithConfig(&blazewaveConnAdapter{conn}, r, tags, metaData, bwp.config.SessionConfig)

	conn.Metadata.Set(sessionKey, session.key)

	bwp.manager.Put(session.key, session)

	// Trigger OnConnect handlers after the session is bound to the connection
	ctx := r.Context()
	for _, handler := range bwp.onConnectHandlers {
		if err := handler(ctx, session); err != nil {
			// If OnConnect handler returns an error, clean up resources
			bwp.manager.Delete(session.key)
			session.Close()
			return err
		}
	}

	return nil
}

// nextLoopIndex advances the loop index
func (bwp *BlazeWavePulse) nextLoopIndex() {
	if int(bwp.loopIndex.Load()) >= math.MaxInt {
		bwp.loopIndex.Store(0)
	}
	bwp.loopIndex.Add(1)
}

// Broadcast sends a proto to all sessions
func (bwp *BlazeWavePulse) Broadcast(ctx context.Context, proto *Proto) error {
	var (
		errs       []error
		sessionMap = bwp.manager.GetAllSessions()
	)
	for _, session := range sessionMap {
		if err := session.SendBinary(ctx, proto.Version, proto.Operation, proto.Sequence, proto.Body); err != nil {
			errs = append(errs, err)
			continue
		}
	}
	return errors.Join(errs...)
}

// BroadcastOthers sends a proto to all sessions except the one with the given key
func (bwp *BlazeWavePulse) BroadcastOthers(ctx context.Context, proto *Proto, excludeSessionKey string) error {
	if len(excludeSessionKey) <= 0 {
		return nil
	}

	sessionMap := bwp.manager.GetAllSessions()
	var errs []error
	for _, session := range sessionMap {
		if session.key == excludeSessionKey {
			continue
		}

		if err := session.SendBinary(ctx, proto.Version, proto.Operation, proto.Sequence, proto.Body); err != nil {
			errs = append(errs, err)
			continue
		}
	}
	return errors.Join(errs...)
}

// SendToSessionKey sends a proto to the session with the given key
func (bwp *BlazeWavePulse) SendToSessionKey(ctx context.Context, sessionKey string, proto *Proto) error {
	session, exists := bwp.manager.Get(sessionKey)
	if !exists {
		return nil
	}
	return session.SendBinary(ctx, proto.Version, proto.Operation, proto.Sequence, proto.Body)
}

// BroadcastToSessionKeys sends a proto to the sessions with the given keys
func (bwp *BlazeWavePulse) BroadcastToSessionKeys(ctx context.Context, proto *Proto, sessionKeys []string, tags ...string) error {

	var (
		errs []error
	)
	for _, sessionKey := range sessionKeys {
		session, exists := bwp.manager.Get(sessionKey)
		if !exists {
			continue
		}

		if len(tags) <= 0 {
			if err := session.SendBinary(ctx, proto.Version, proto.Operation, proto.Sequence, proto.Body); err != nil {
				errs = append(errs, err)
				continue
			}
		} else {
			for _, tag := range tags {
				if _, exists := session.Tags()[tag]; exists {
					if err := session.SendBinary(ctx, proto.Version, proto.Operation, proto.Sequence, proto.Body); err != nil {
						errs = append(errs, err)
						continue
					}
				}
			}
		}

	}
	return errors.Join(errs...)
}

// BroadcastToSessionTags broadcasts a proto to sessions with specific tags
func (bwp *BlazeWavePulse) BroadcastToSessionTags(ctx context.Context, proto *Proto, tags ...string) error {
	if len(tags) <= 0 {
		return nil
	}
	var (
		errs       []error
		sessionMap = bwp.manager.GetAllSessions()
	)
	for _, session := range sessionMap {
		for _, tag := range tags {
			if _, exists := session.Tags()[tag]; exists {
				if err := session.SendBinary(ctx, proto.Version, proto.Operation, proto.Sequence, proto.Body); err != nil {
					errs = append(errs, err)
					continue
				}
			}
		}
	}
	return errors.Join(errs...)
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

// ClearAllSessions removes all sessions
func (bwp *BlazeWavePulse) ClearAllSessions() {
	bwp.manager.Clear()
}

// GetConfig returns the current configuration
func (bwp *BlazeWavePulse) GetConfig() *Config {
	return bwp.config.Clone()
}
