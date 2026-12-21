# Changes

English | [中文](CHANGES_zh.md)

## Unreleased

Based on `15d882d`. Requires BlazeWave v2.0.1 or later (`AcceptOptions.Init`, `Conn.WriteFrame(s)`, `Conn.SetWriteDeadline`, `Conn.WriteParts`).

### Added

- `Config.ReadBufferSize` (default 4096): size of the read buffer each connection keeps resident.
- `Config.DiscardRequest`: the session no longer keeps the handshake `*http.Request`, saving about 1.6 KiB per connection.
- `SessionConfig.WriteStallLimit` (default 30 s): a session whose single write blocks longer than this is closed, and enqueueing returns `ErrWriteStalled`.
- `RingConfig.MaxRingSize` (default 1024): the outbound queue doubles on demand from `RingSize` up to this limit, and shrinks back when empty.
- `Stats()`: session count, `RingFull`, `RingGrow`, `WriteErrors`, `WriteStalled`.
- `Stop()`: closes all sessions, waits for pending writes to finish, and stops the write pool and the timers of a self-created `RingPool`.
- `ErrWriteStalled`.

### Changed

- **Module path is now `github.com/heyehang/blazewave-pulse/v2`** (was `heyehang/blazewave-pulse`), so it can be installed with `go get`. Update imports; the package name is still `blazewavepulse`. BlazeWave is now imported as `github.com/heyehang/blazewave/v2`.
- **Broadcast shares one encoded frame.** The outbound queues of all target sessions point to the same reference-counted buffer; one broadcast to 256 sessions allocates about 1.3 KB, independent of payload size.
- **Writes are done by shared workers.** Sessions no longer each have their own write goroutine; `GOMAXPROCS × 16` workers (64–256) each coalesce up to 16 frames / 64 KiB per write, and slow-write sessions are handed to a separate set of 8 workers.
- **Broadcasts to more than 64 sessions enqueue in parallel**, split into chunks by `GOMAXPROCS`.
- **Session table add and remove are O(1).** The full snapshot is rebuilt on demand only at broadcast time; tag broadcast uses a reverse index and deduplicates across tags.
- **Callback registration is now copy-on-write**: dispatch takes no lock and makes no copy; callbacks can be registered at runtime.
- **Sessions are registered before the read loop starts** (via BlazeWave's `DynamicPools.Init`), so messages that arrive immediately after connecting are no longer lost.
- `Ring` is now a locked ring queue: `RingBufferInterface` and `Ring.Get` / `GetAdv` / `Set` / `SetAdv` are removed, and `NewGrowingRing`, `Push`, `Release`, `Grows` are added. **Breaking**: code that used `Ring` directly must be updated.
- The default read buffer drops from 8 KiB to 4 KiB; the write buffer is now borrowed temporarily only on the generic write path (a BlazeWave-side change).

### Fixed

- The session snapshot was rebuilt outside the lock; when rebuilds interleaved, an old snapshot overwrote a new one and new sessions never received broadcasts.
- A session leaked permanently when its connection closed before the session was registered.
- About 170 goroutines started early by the write pool leaked after `Stop()`.
- The heartbeat timers of a self-created `RingPool` were not shut down with the instance, leaking 64 goroutines and about 10 MB per instance.
- `nextPowerOfTwo` doubled values that were already powers of 2, doubling the bucket count so the slice pool never hit.
- Data race between lazy initialization of the write pool and the slow-write check.
- The batch write array escaped to the heap, allocating about 2.5 KB extra per session per message.
- **`Proto.ReadBinary` did not check whether `packLen` exceeds the number of bytes received.** A client message with `packLen` larger than the actual length (or smaller than 16) caused an out-of-bounds panic; the read loop has no `recover`, so the process exited. It now returns `ErrProtoPackLen`, and the connection is handled as a parse failure.
- `Config.Validate()` panicked when `SessionConfig` or `RingConfig` was nil. It now fills in empty structs with default values.
- Broadcast and targeted send methods panicked when passed a nil `proto`. They now return `ErrMessageNil`.

### Known issues

- Outbound bodies are not limited by `MaxBodySize`.
- At low rates, CPU per message is several times higher than at high rates, mainly from the kernel waking the peer; see [Performance characteristics](docs/understanding/performance.md#each-message-costs-more-at-low-rates).
## 15d882d

Initial version.
