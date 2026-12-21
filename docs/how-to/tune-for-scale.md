# Tune memory for connection scale

English | [中文](../zh/how-to/tune-for-scale.md)

This page tells you which configuration options to change and how to estimate memory at tens of thousands to hundreds of thousands of connections. For what per-connection memory consists of, see [Performance characteristics](../understanding/performance.md#per-connection-memory).

## Estimate first

Resident memory per server connection (Go heap plus stack, excluding the kernel), measured at 200k connections:

| Configuration | Heap | Stack | Total |
| --- | --- | --- | --- |
| Default | 10.9 KiB | 4.0 KiB | 14.9 KiB |
| `ReadBufferSize: 2048` + `DiscardRequest: true` | 7.3 KiB | 4.0 KiB | 11.3 KiB |

Add about 3–5 KiB per TCP connection in the kernel (an estimate, not yet measured on Linux). During sustained broadcast, Go's GC lets the heap peak at about 2× the live heap; see `GOMEMLIMIT` below.

Example: 200k connections with the default configuration have about 3 GB live, a GC peak of about 5–6 GB, plus about 1 GB in the kernel.

## Lower the read buffer when messages are small

If messages from clients are mostly within 2 KiB:

```go
cfg := blazewavepulse.DefaultConfig()
cfg.ReadBufferSize = 2048
pulse := blazewavepulse.NewBlazeWavePulse(cfg)
```

The resident read buffer per connection drops from 4 KiB to 2 KiB. Frames larger than the buffer are still read in full; they just take more reads. If you pass your own buffer pool with `WithBlazeWavePulsePool`, this option has no effect, and the read buffer size is determined by your pool.

## Discard the original request when you do not need it

```go
cfg.DiscardRequest = true
```

By default, each session keeps the handshake `*http.Request` (headers, URL, context), about 1.5 KiB per connection. With this option set, `Session.Request()` returns nil. If you need information from the request, extract it in `HandleRequestWithProperties` and put it into `metaData`:

```go
meta := map[string]any{
	"uid": r.URL.Query().Get("uid"),
	"ip":  r.Header.Get("X-Forwarded-For"),
}
pulse.HandleRequestWithProperties(w, r, nil, meta)
```

Then read it in callbacks with `session.Get("uid")`.

## Cap the GC

Set the environment variables in systemd or the container:

```sh
GOMEMLIMIT=16GiB   # 32 GB machine; use 8GiB on a 16 GB machine
GOGC=200
```

`GOMEMLIMIT` is a soft limit: as the heap approaches it, the GC runs more aggressively to keep the process from being OOM-killed. `GOGC=200` halves the number of GC cycles, and the peak is still bounded by `GOMEMLIMIT`. Do not use `GOGC=off` and rely on `GOMEMLIMIT` alone: when the live heap nears the limit, the GC runs continuously and saturates the CPU.

## Heartbeat interval

```go
cfg.HeartbeatInterval = 25 * time.Second
cfg.HeartbeatTimeout = 10 * time.Second
```

The default is 8 s. With many connections you can relax it to 25–30 s: 200k connections with one heartbeat every 30 s is about 6,700 heartbeats/s, which is negligible overhead. If there is a load balancer in front, the heartbeat interval must be smaller than its idle timeout, or the load balancer silently drops connections.

## Outbound queue

```go
cfg.SessionConfig.RingConfig.RingSize = 8      // initial slot count, rounded up to a power of 2
cfg.SessionConfig.RingConfig.MaxRingSize = 1024 // doubles when full, up to this limit
```

The defaults suit most scenarios. The initial 8 slots are 24 B each, and the queue doubles only when the peer reads slowly and messages back up; after growing, the queue shrinks back to its initial size once empty. Increase `MaxRingSize` only if you frequently see `ErrRingFull` during burst broadcasts.

## Next steps

- Operating system and systemd configuration: [Deploy on Ubuntu 24.04](deploy-linux.md)
- All configuration options: [Configuration](../reference/config.md)
