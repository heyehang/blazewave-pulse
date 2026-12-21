# Design decisions

English | [中文](../zh/understanding/design-decisions.md)

This page explains why Pulse is designed the way it is: what was chosen, what was given up, and which attempts were withdrawn after measurement. For measured data, see [Performance characteristics](performance.md).

## Broadcasts share one encoded frame

**Choice**: a broadcast encodes the WebSocket frame header, the application header, and the body once into a reference-counted buffer `refBuf`, and the outbound queues of all target sessions point to it.

**Reason**: the cost of a broadcast should depend only on "how many writes", not on "how many copies". Today a broadcast to 256 sessions allocates about 1.3 KB, the same for a 64 B and a 4 KiB payload: the body is copied only once.

**Cost**: reference counting is needed to decide when to recycle the buffer, and every path that holds a reference (enqueue, write completion, drop on session close) must release it exactly once. All of these paths are covered by tests. See [Data structures: refBuf reference counting](data-structures.md#refbuf-reference-counting).

## The outbound queue is a locked ring, not a lock-free ring

**Choice**: each session has one `Ring`, protected by a mutex. It starts with 8 slots, doubles up to `MaxRingSize` (default 1024) when full, and shrinks back to its initial size when empty.

**Reason**: the producer side is already serialized by `Session.sendMu`, and at most one worker consumes at a time. A lock-free implementation gains no concurrency here, yet all of its complexity would sit in this one place. Switching to a locked ring cut the code from 370 lines to 215 lines with no measurable performance difference.

**Why only 8 initial slots**: most of the time the queue is empty or holds only a few frames. Growing on demand keeps the slot array of an idle connection small; only slow clients grow to the limit. The number of growths is recorded in `Stats().RingGrow`.

## Writes are done by shared workers, not one write goroutine per connection

**Choice**: when a session's ring goes from empty to non-empty, the session is submitted to the write pool. `GOMAXPROCS × 16` workers (64–256) take sessions and write up to 16 frames / 64 KiB in one combined write. There are also 8 slow-write workers.

**Reason**: one write goroutine per connection means 200k extra stacks for 200k connections (at least 2 KiB each). Shared workers mean idle connections hold no write resources, and the write concurrency is set by the CPU count.

**How slow writes are handled**: a watchdog checks in-progress writes every 5 ms. A session whose write has taken longer than 1 second is marked slow and gets a write timeout of `WriteStallLimit` (default 30 s). From then on its writes go to the slow-write workers and no longer occupy the main pool. A session whose write has stalled longer than that limit is closed on its next enqueue.

**Approaches measured and withdrawn**:

| Approach | Result | Reason |
| --- | --- | --- |
| More workers (measured 64 / 160 / 256 / 512) | No monotonic gain | The write ceiling is in the system calls, not the worker count; the CPU-based count is kept |
| Remove frame coalescing and call `WriteFrame` per frame during bursts | Burst median went from 190 ms to 218 ms | Coalescing reduces system calls, and the copy is cheaper |
| Run every write in its own goroutine and let the worker leave on timeout | Fixed-rate 256-connection median rose from 24.2 ms to 29.1 ms, with more allocations | Added scheduling cost to every write for the sake of a few slow writes; replaced by the current watchdog + slow-write pool |
| Per-shard local queues in the write pool | 4.60 µs → 4.77 µs per message, no improvement in arrival p99 | The channel handoff is only about 9%, and sharding did not save it |

**Deferred approach**: an optional write coalescing window (for example 1 ms). At the knee, 75% of CPU is spent in single-frame write system calls, and at high per-session rates this could halve the system calls. However, it adds latency, gives no benefit at low rates, and its effect can only be measured on Linux TCP.

## The session snapshot is rebuilt on demand, with no pre-declared capacity

**Choice**: adding or removing a session only updates the buckets and the tag index and increments the version number. A full broadcast rebuilds the snapshot once only when it finds the snapshot version behind.

**Reason**: previously every `Put` / `Delete` copied the whole snapshot (copy-on-write), so connecting was O(N), and writing 100k sessions into the manager alone took 40 s. Letting callers pre-declare a capacity (for example 100k or 200k) to reduce growth was considered, but that would only save the slice growth, not the copy on every change. With on-demand rebuilds, add and remove are O(1) (about 80 ns with 500k sessions). A rebuild happens only when something changed between two broadcasts, at most once per broadcast (about 4.7 ms for 500k sessions, negligible compared with a single 500k fan-out).

## Callback registration uses copy-on-write

**Choice**: registering a callback copies the handler list and replaces it atomically. Dispatch reads the atomic pointer without locking or copying.

**Reason**: callbacks are registered at startup, while dispatch happens on every message. The read path has zero overhead; a slightly slower write path does not matter. BlazeWave's event dispatch uses the same approach: without middleware, each message dispatch takes about 4.4 ns with zero allocations.

## Why reads use one goroutine per connection

**Current state**: each connection has one blocking read goroutine, which holds a `bufio.Reader` (4 KiB by default), a stack of about 4 KiB, and a message buffer that grows to the largest inbound message. The write buffer is borrowed only temporarily on the general write path.

**Reason**: this is the standard model of Go networking. The runtime netpoller waits for readiness, the code is simple, and latency is lowest. At 200k connections, the read side totals about 8 KiB per connection, which is still acceptable.

**Limit**: above 500k connections, stacks and read buffers become the dominant memory. The planned phase two is "readiness notification + worker pool": wait for readability with epoll / kqueue and borrow a goroutine and buffer only when data is available, with the goal of cutting per-connection memory by more than half again. Phase three (fully non-blocking incremental parsing) will be decided based on the results of phase two. Until then, `ReadBufferSize` and `DiscardRequest` can reduce memory by about 25%. See [Tuning for large connection counts](../how-to/tune-for-scale.md).

## TLS terminates at the load balancer

Pulse does not do TLS. TLS adds handshake state, read/write buffers, and encryption CPU to every connection. Terminating it at the load balancer keeps the server's per-connection memory and CPU more predictable and makes certificates easier to manage centrally. For deployment advice, see [Deploying on Linux](../how-to/deploy-linux.md).
