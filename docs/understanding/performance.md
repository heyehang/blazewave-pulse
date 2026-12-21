# Performance characteristics

English | [中文](../zh/understanding/performance.md)

This page explains what determines Pulse's performance and where its limits are. The data comes from an Apple M1 Max (10 cores, 32 GB), macOS 15.8, Go 1.27.4, with the server at `GOMAXPROCS=4` and the server and clients connected over a Unix socket. For raw results, see [bench/results](../../bench/results/). For how to reproduce them, see [Running load tests](../how-to/run-load-tests.md).

**This has not yet been measured over TCP on a physical Linux machine.** The numbers below are suitable for understanding the characteristics and estimating orders of magnitude; do not use them directly as production capacity.

## The cost of one delivery

A "delivery" means writing one message to one session. A broadcast to N sessions is N deliveries.

Near the knee, each delivery costs about 6–9 µs of server CPU, distributed as follows:

| Where it goes | Share |
| --- | --- |
| Socket write system calls (almost all single-frame `WriteFrame`) | About 75% |
| Channel handoff in the write pool | About 9% |
| Go scheduling | About 6% |
| User-space code of Pulse and BlazeWave themselves | Under 2% |

The server's ceiling is therefore set mainly by the kernel. Further optimizing framework code yields little; what clearly raises the ceiling is reducing system calls (frame coalescing, batched writes) or adding cores.

## Throughput knee

The knee is the rate at which the server starts to fall behind: draining one round of broadcasts takes longer than the broadcast interval. For the detection rules, see [Load test environment variables](../reference/load-test-env.md#testbaselineramp-finding-the-knee).

| Connections | Knee (deliveries/s, 4 cores) | Arrival p99 (one step before the knee) |
| --- | --- | --- |
| 1024 / 4096 | About 610k | 1024 connections × 400/s: 3.0 ms |
| 50k / 100k | 500k–600k | 10k connections × 20/s soak test: 23 ms |
| 200k | About 400k | 200k connections × 1/s: 0.94 s |

The more connections, the lower the knee: sessions and buffers are spread across more memory, the cache hit rate drops, and GC has more objects to scan. From 100k to 200k connections, the knee drops by about 20%.

## Full-broadcast latency is set by the total fan-out

A full broadcast has to write N times. 4 cores deliver about 400k–600k per second, so getting one message to everyone takes at least:

| Connections | Lower bound for draining one round |
| --- | --- |
| 10k | About 20 ms |
| 50k | About 90 ms |
| 100k | About 170 ms |
| 200k | About 0.5 s (measured p50 0.5–0.7 s, p99 about 1 s) |

This is the physical lower bound of writing N times serially. It does not depend on the broadcast rate and is not caused by queueing. Two conclusions follow:

- "Arrival p99 within 50 ms" is achievable only up to 10k–20k connections. Set SLOs per connection-count tier.
- If the application requires a full broadcast to 200k users to arrive within 200 ms, it needs about 5 times the delivery capacity: add cores, shard by room, or spread across multiple machines.

## Each message costs more at low rates

At 1024 connections × 20/s, each delivery costs about 12.5 µs, and a single write system call about 8.9 µs; at high rates a single write takes only about 2.6 µs. The reason is that at low rates the peer's reading thread has already gone to sleep, so every write makes the kernel wake the peer once more. This cannot be fixed in server code; write pool submission accounts for only 2.7%.

## Per-connection memory

Measured with 200k connections, counting only Go heap plus stacks, excluding the kernel:

| Configuration | Heap | Stack | Total | Live heap at 200k connections |
| --- | --- | --- | --- | --- |
| Default (`ReadBufferSize = 4096`) | 10.9 KiB | 4.0 KiB | 14.9 KiB | 2.2 GB |
| `ReadBufferSize = 2048` + `DiscardRequest` | 7.3 KiB | 4.0 KiB | 11.3 KiB | 1.5 GB |

For what each item is, see [Data structures: what each connection uses](data-structures.md#what-each-connection-uses). In addition:

- Estimate 3–5 KiB of kernel memory per TCP connection (socket, file, epoll entry); send and receive buffers take more during bursts.
- Under continuous broadcasting with `GOGC=100`, the heap grows to about 2 times the live heap before GC triggers (in the 200k-connection soak test, heapInuse fluctuated between 3.5 and 4.8 GB). This is normal; in production, cap it with `GOMEMLIMIT`.
- At 15 KiB each, 500k connections need about 7.2 GB of Go heap plus stacks, and about 18–20 GB including GC headroom and the kernel. A significant further reduction requires the read goroutine and read buffer to be held only when data is available. See [Design decisions](design-decisions.md#why-reads-use-one-goroutine-per-connection).

For tuning, see [Tuning for large connection counts](../how-to/tune-for-scale.md).

## Connection setup and churn

- Connection setup runs at 17k–20k/s (200k connections, Unix socket).
- Registering and removing a session in the session table is O(1): about 80 ns per add or remove with 500k sessions, with zero allocations. The full session snapshot is rebuilt on demand only at broadcast time; one rebuild takes about 4.7 ms with 500k sessions.
- 200k steady connections plus 1000 connects and disconnects per second for 60 s: all 60k dials succeed, the session count returns to 200k immediately, and all messages to the steady connections are delivered.

## Stability

| Scenario | Deliveries | Result |
| --- | --- | --- |
| 10k connections × 20/s, 30 minutes | 360 million | Zero loss; no growth in goroutines, fds, or heap |
| 200k connections × 1/s, 10 minutes | 120 million | Zero loss, zero write errors, 0% drift in goroutines and fds |
| 200k steady + 1000 churn per second | 14 million | Zero loss; all 8728 write errors came from churn connections that dropped abruptly |

## Microbenchmarks

No network involved: the connection is a no-op implementation, so these measure enqueueing, write pool scheduling, and the workers themselves. `go test -run '^$' -bench . -benchmem`.

| Benchmark | Result | Allocations |
| --- | --- | --- |
| `BroadcastFanout` 32 sessions, 64 B | 7.2 µs | 49 B, 1 alloc |
| `BroadcastFanout` 256 sessions, 64 B | 234 µs | 1.3 KB, 23 allocs |
| `BroadcastEnqueue` 10k sessions | 6.3 ms | 2.0 KB, 26 allocs |
| `BroadcastTag` 100 matches among 10k sessions | 114 µs | 7.8 KB, 37 allocs |
| `BroadcastTag` all 10k sessions match | 6.2 ms | 903 KB, 120 allocs |
| `SendBinary` | 166 ns | 0 |
| `ManagerChurn` 10k / 100k / 500k sessions | 76 / 85 / 83 ns | 0 |
| `ManagerSnapshotAfterChurn` 10k / 100k / 500k sessions | 0.07 / 0.64 / 4.7 ms | 2 allocs |

Allocations for a full broadcast are essentially independent of the session count: the frame is encoded only once. Above 64 sessions, enqueueing is split into chunks by `GOMAXPROCS` and run in parallel, and the allocations come from the chunk goroutines and error slices. A tag broadcast creates a new dedup set and result slice every time, so allocations grow with the number of matches.

For microbenchmarks of the BlazeWave layer (reads, writes, event dispatch), see [BlazeWave performance characteristics](https://github.com/heyehang/blazewave/blob/main/docs/understanding/performance.md).
