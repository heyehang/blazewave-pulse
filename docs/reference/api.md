# API

English | [中文](../zh/reference/api.md)

The package name is `blazewavepulse`. All methods are safe to call concurrently from multiple goroutines.

## Construction and lifecycle

| Method | Description |
| --- | --- |
| `New() *BlazeWavePulse` | Constructs an instance with `DefaultConfig()` |
| `NewBlazeWavePulse(config *Config, options ...BlazeWavePulseOption) *BlazeWavePulse` | Constructs an instance with the given config. See [Configuration](config.md) |
| `(*BlazeWavePulse) Stop()` | Closes all sessions, waits for their pending writes to finish, and stops the write workers. The buffer pool and timers that Pulse created itself are also closed. The instance cannot be used afterwards |
| `(*BlazeWavePulse) GetConfig() *Config` | Returns a copy of the config |

## Accepting connections

| Method | Description |
| --- | --- |
| `HandleRequest(w, r) error` | Completes the WebSocket handshake, registers the session, and returns immediately. If the handshake fails, an error response has already been written to `w` |
| `HandleRequestWithProperties(w, r, tags map[string]struct{}, metaData map[string]any) error` | Same as above, and also sets tags and metadata on the session. `tags` is used by `BroadcastToSessionTags`; `metaData` can be read with `Session.Get` |

The session is registered before the BlazeWave read loop starts. Messages that the client sends right after the handshake, and connections that drop right away, therefore always have a matching session.

The `OnConnect` callbacks run after the session is registered. If any callback returns an error, the session is removed, the connection is closed, and `HandleRequest*` returns that error.

## Sending

| Method | Target | Description |
| --- | --- | --- |
| `Broadcast(ctx, proto) error` | All sessions | The body is copied only once |
| `BroadcastOthers(ctx, proto, excludeKey) error` | All sessions except `excludeKey` | |
| `BroadcastToSessionTags(ctx, proto, tags...) error` | Sessions that have any of the tags | Each session receives the message only once. Does nothing when no tags are passed |
| `BroadcastToSessionKeys(ctx, proto, keys, tags...) error` | Sessions with the given keys | If tags are passed, only sessions among them that have any of the tags receive the message. Keys that do not exist are skipped |
| `SendToSessionKey(ctx, key, proto) error` | One session | Returns nil if the key does not exist |
| `(*Session) SendBinary(ctx, ver, op, seq, body) error` | This session | Copies the body |

All send methods only put the message into the session's outbound queue; they do not wait for the write to complete. After the call returns, `proto.Body` can be reused. If `proto` is nil, the method returns `ErrMessageNil` and sends nothing. The returned error is an `errors.Join` of the per-session errors. See [Errors and stats](errors-and-stats.md).

The send methods in the current version do not use `ctx`: enqueueing does not block and is not aborted when `ctx` is canceled.

## Event callbacks

Each `OnXxx` can be called multiple times and can take several callbacks at once. Callbacks run in registration order; if one returns an error, the remaining ones do not run. Callbacks can be registered while the server is running and apply to later events.

| Method | When it fires |
| --- | --- |
| `OnConnect(func(ctx, *Session) error)` | After the session is registered, before `HandleRequest*` returns |
| `OnBinaryMessage(func(ctx, *Session, *Proto) error)` | A binary message is received and decoded successfully. Each message is decoded only once, and all callbacks share the same `*Proto` |
| `OnClose(func(ctx, *Session, code, reason) error)` | The peer sends a close frame |
| `OnDisconnect(func(ctx, *Session) error)` | The connection is closed because of a disconnect, a read error, a heartbeat timeout, a write error, or a write stall |
| `OnError(func(ctx, *Session, err) error)` | Message decoding fails, or an `OnBinaryMessage` callback returns an error |
| `OnPing(func(ctx, *Session, payload) error)` | A ping is received (BlazeWave replies with the pong automatically) |
| `OnPong(func(ctx, *Session, payload) error)` | A pong is received |

### Three things to watch in callbacks

1. **An error from `OnBinaryMessage` or from decoding closes the connection**: BlazeWave calls `OnError` first and then closes the connection. If you only want to log the error without disconnecting, handle it in the callback and return nil.
2. **`proto.Body` and `payload` are valid only during the callback**: they point into the connection's read buffer, which the next message overwrites. Copy them if you need to keep them. `Broadcast` and `SendBinary` copy internally, so you can pass them directly.
3. **Callbacks run synchronously in the connection's read loop**: while a callback blocks, the connection reads no more messages (including pongs). Move slow work to another goroutine.

### Which callback fires on close

| Close source | `OnClose` | `OnDisconnect` |
| --- | --- | --- |
| Peer sends a close frame | Fires | Does not fire |
| Disconnect, read error, heartbeat timeout | Does not fire | Fires |
| Write error, write stall (`ErrWriteStalled`) | Does not fire | Fires |
| Application calls `CloseSession` / `CloseAllSessions` / `ClearAllSessions` / `Stop` | Does not fire | Does not fire |
| Application calls `Session.Close()` directly | Does not fire | Fires |

Both callbacks run before the session is removed, so the callback can still read metadata from `session`.

## Session management

| Method | Description |
| --- | --- |
| `GetSession(key) (*Session, bool)` | Looks up a session by key |
| `HasSession(key) bool` | |
| `GetSessionCount() int` | |
| `GetAllKeys() []string` | Newly allocated slice |
| `GetAllSessions() map[string]*Session` | Newly allocated map. Expensive with many sessions; do not call it on a hot path |
| `GetSessionStats() []int` | Session count per bucket |
| `CloseSession(key)` | Removes and closes one session |
| `CloseAllSessions()` / `ClearAllSessions()` | Removes and closes all sessions |
| `Stats() Stats` | Session count and outbound counters. See [Errors and stats](errors-and-stats.md) |

## Session

| Method | Description |
| --- | --- |
| `Key() string` | Unique key generated when the connection is established |
| `Tags() map[string]struct{}` | Tags passed in when the connection is established. Read-only; do not modify |
| `Request() *http.Request` | The handshake request. Returns nil when `DiscardRequest` is true |
| `CreatedAt() time.Time` | |
| `Set(key, value)` / `Get(key)` / `MustGet(key)` / `UnSet(key)` | Session-level metadata, protected by a lock, safe for concurrent access |
| `SendBinary(ctx, ver, op, seq, body) error` | Sends to this session |
| `Close()` | Closes the connection. Can be called more than once. The session is removed from the table in the disconnect callback that follows |

## Proto

```go
type Proto struct {
	Version   int32
	Operation int32
	Sequence  int32
	Body      []byte
}
```

| Method | Description |
| --- | --- |
| `Init(ver, op, seq, body)` | Sets the fields and copies the body |
| `ReadBinary(payload) error` | Parses according to the [wire protocol](protocol.md). `Body` points into `payload` and is not copied |
| `Reset()` | Clears the fields |

`Version` takes only 16 bits on the wire.
