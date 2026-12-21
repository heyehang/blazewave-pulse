# Configuration

English | [中文](../zh/reference/config.md)

`Config` is passed to `NewBlazeWavePulse`. Passing nil or using `New()` uses `DefaultConfig()`. The constructor calls `Validate()`, which replaces invalid values with defaults instead of returning an error.

Start from `DefaultConfig()` and change what you need. Writing a `&Config{...}` literal directly also works: if `SessionConfig` or its `RingConfig` is nil, `Validate()` fills in an empty struct and then sets each field to its default as described below.

```go
cfg := blazewavepulse.DefaultConfig()
cfg.ReadBufferSize = 2048
pulse := blazewavepulse.NewBlazeWavePulse(cfg)
```

## Config

| Field | JSON | Default | Description |
| --- | --- | --- | --- |
| `BucketCount` | `bucket_count` | 32 | Number of buckets in the session table. Rounded up to a power of 2 if it is not one |
| `HeartbeatInterval` | `heartbeat_interval` | 8 s | Interval between pings. 0 disables the heartbeat; a negative value is changed to 8 s |
| `HeartbeatTimeout` | `heartbeat_timeout` | 10 s | If no pong or other data arrives within this time after a ping is sent, the connection is closed. A negative value is changed to 10 s |
| `ReadBufferSize` | `read_buffer_size` | 4096 | Resident read buffer per connection, in bytes. Larger frames are still read in full. Has no effect when you pass your own pool with `WithBlazeWavePulsePool` |
| `DiscardRequest` | `discard_request` | false | When true, the session does not keep the handshake `*http.Request`, which saves about 1.5 KiB per connection; `Session.Request()` returns nil |
| `SessionConfig` | `session_config` | See below | Session configuration |

## SessionConfig

| Field | JSON | Default | Description |
| --- | --- | --- | --- |
| `WriteStallLimit` | `write_stall_limit` | 30 s | Once a single write has blocked for longer than this, new messages return `ErrWriteStalled` and the session is closed |
| `RingConfig` | `ring_config` | See below | Per-session outbound queue |
| `WriteLoopSleepDuration` | `write_loop_sleep_duration` | 100 µs | **No longer has any effect**; kept only for compatibility. Sessions no longer have their own write loop |

## RingConfig

| Field | JSON | Default | Description |
| --- | --- | --- | --- |
| `RingSize` | `ring_size` | 7 (rounded to 8) | Initial number of slots in each session's outbound queue, rounded up to a power of 2 |
| `MaxRingSize` | `max_ring_size` | 1024 | Upper limit for doubling the queue when it is full. At the limit, new messages return `ErrRingFull`. If smaller than `RingSize`, it is changed to `RingSize` |

## Constructor options

| Option | Description |
| --- | --- |
| `WithBlazeWavePulseServer(*blazewave.Server)` | Uses a BlazeWave `Server` that you construct yourself (for example, to set `OriginPatterns` or compression). In this case `HeartbeatInterval` / `HeartbeatTimeout` are not applied to that Server; set them yourself with `blazewave.WithServerHeartbeatInterval/Timeout` |
| `WithBlazeWavePulsePool(*pool.RingPool)` | Uses your own read/write buffer pool and timer shards. In this case `ReadBufferSize` has no effect, and Pulse does not close the pool |
| `WithBlazeWavePulseManager(...)` | For tests only |

## Fixed values

These values are hard-coded and cannot be configured:

| Name | Value | Description |
| --- | --- | --- |
| `MaxBodySize` | 4096 B | Inbound body limit. Outbound is currently **not checked** |
| Serial broadcast limit | 64 sessions | With at most 64 target sessions, messages are enqueued serially in the caller's goroutine; with more, the work is split into segments by `GOMAXPROCS` and run in parallel |
| Main write workers | `GOMAXPROCS × 16`, between 64 and 256 | Shared write workers |
| Slow-write workers | 8 | Sessions with a single write longer than 1 s are written by these workers from then on |
| Slow-write threshold | 1 s | If a single write takes longer than this, the session is marked slow |
| Slow-write check interval | 5 ms | Runs only while a write is in progress |
| Write coalescing | Up to 16 frames or 64 KiB per write | Frames already queued for the same session are combined into one system call |
