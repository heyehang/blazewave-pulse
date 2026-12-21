# 2026-12-20: Local capacity: TCP loopback limit and Unix knee

English | [中文](../zh/results/2026-12-20-macos-capacity.md)

| Item | Value |
| --- | --- |
| Machine | Apple M1 Max (8P + 2E), macOS 15.8.3 |
| Go | 1.27.4 |
| Server | Test process, `GOMAXPROCS=4` |
| Client | 1 child process, `GOMAXPROCS=4` (1–4 processes in the matrix section) |
| Test | `TestBaselineRamp`, 64 B, 5 s per step, SLO 50 ms |

## Conclusions

- **Local TCP measures the limit of macOS loopback**: packet reception on lo0 is handled by a single kernel thread, `kernel_task` at about 108%, about 85k packets per second. The knee is fixed at about 51k deliveries/s, while the server uses only about 1 core.
- **Over Unix sockets the server knee is about 610k deliveries/s**, using about 3 cores; at 410k/s arrival p99 is 3–12 ms.
- **75% of server CPU is spent in socket write system calls**, about 9% in write pool channel handoff, and about 6% in Go scheduling; Pulse and BlazeWave's own code account for less than 2%.
- **Reducing write workers from 64 to 4, 8 or 16 makes no difference**, so it is not a tuning direction.
- **Multiple virtual NICs cannot break the local TCP limit**: all packets destined for a local address are delivered by lo0.

## TCP loopback

| Scenario | Deliveries/s | Arrival p99 | Server write p99 | Drain p90 | CPU | µs/delivery | Verdict |
| --- | --- | --- | --- | --- | --- | --- | --- |
| 1024 × 20/s | 20,480 | 20.7 ms | 5.7 ms | 5.8 ms | 50% | 24.8 | Pass |
| 1024 × 50/s | 51,200 | 3.1 s | 6–8 ms | 5.4 ms | 77–83% | 21.3 | Knee |

At the knee, 88% of server CPU is in socket write system calls, averaging about 21 µs per write, held back by the kernel's loopback delivery.

## Unix socket

| Scenario | Deliveries/s | Arrival p50 / p99 / max | Server write p99 | Drain p90 | CPU | µs/delivery | Verdict |
| --- | --- | --- | --- | --- | --- | --- | --- |
| 1024 × 400/s | 409,600 | 1.0 / 3.0 / 7.4 ms | 1.7 ms | 1.9 ms | 227% | 5.96 | Pass |
| 1024 × 600/s | 614,400 | 1.1 / 3.5–3.9 / 11–19 ms | 1.5 ms | 3.2–3.4 ms | 307–313% | 5.6–5.7 | Knee |
| 4096 × 100/s | 409,600 | 3.9 / 11.9 / 19.4 ms | 5.2 ms | 7.1 ms | 220% | 5.84 | Pass |
| 4096 × 150/s | 614,400 | 4.1–4.3 / 12.6–17.8 / 24–57 ms | 5.8–6.7 ms | 7.3–12.4 ms | 288–299% | 5.4–5.5 | Knee |

All knees are judged by "drain exceeds the broadcast interval"; at that point arrival p99 is still within the SLO.

## Local address and virtual NIC matrix

Clients are bound to 127.0.0.1, the en7 address, and the addresses of 2 or 4 feth NICs respectively; each group runs 1024 and 4096 connections.

| Client address | 1024 connections | 4096 connections | Peak lo0 packets received/s | Peak `kernel_task` |
| --- | --- | --- | --- | --- |
| 127.0.0.1 | Knee already at 100/s | Knee already at 100/s | 198k | 115% |
| en7 (non-127 local address) | 200/s passes, knee at 400/s | Knee already at 100/s | 534k | 132% |
| feth × 4 | 200/s passes, knee at 400/s | Knee already at 100/s | 458k | 123% |
| Unix socket | Knee at 600/s | Knee at 200/s | — | — |

The feth NICs' own receive counters always stay at 0; all traffic goes through lo0. With a non-127 local address lo0 takes the fast path, which is better than 127.0.0.1 but still far below Unix sockets.

## Number of write workers

| worker | 1024 × 20/s arrival p99 | 1024 × 400/s arrival p99 | 4096 × 200/s arrival p99 |
| --- | --- | --- | --- |
| 64 | 33.1 ms | 4.0 ms | 719 ms |
| 16 | 25.7 ms | 10.0 ms | 713 ms |
| 8 | 29.1 ms | 3.5 ms | 748 ms |
| 4 | 29.7 ms | 4.0 ms | 647 ms |

All differences are within run-to-run variance.

## Low rates

At 1024 × 20/s, CPU per delivery is 12.5 µs and a single write system call takes about 8.9 µs; at high rates a single write takes about 2.6 µs. At low rates the peer's reader thread has already gone to sleep, so every write makes the kernel wake the peer up as well. Write pool submission accounts for only 2.7%.

## Fixes in the same period

This round fixed the following in BlazeWave: all read goroutines on the read side contending for the same ctx lock (client arrival p99 at 4096 connections dropped from 800 ms to 18 ms), bytes being dropped during the handshake, and `close` possibly returning a buffer that is still being written to the pool. After server write buffers were changed to be borrowed lazily, the heap at 4096 connections dropped from 132 MB to 89 MB, and CPU per delivery below the knee dropped by 5–8%.
