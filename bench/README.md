# Load tests

English | [中文](zh/README.md)

This directory describes what Pulse measures and how results are judged, and collects a dated summary of each load test run. For commands, see [Run load tests](../docs/how-to/run-load-tests.md); for environment variables, see [Load test environment variables](../docs/reference/load-test-env.md); for how to interpret the results, see [Performance characteristics](../docs/understanding/performance.md).

## Current conclusions

| Metric | Value | Conditions |
| --- | --- | --- |
| Throughput knee | About 610k deliveries/s | 1024 / 4096 connections, 4 server cores |
| Throughput knee | 500k–600k/s | 50k / 100k connections |
| Throughput knee | About 400k/s | 200k connections |
| Arrival p99 | 3.0 ms | 1024 connections × 400/s |
| Memory per connection (Go heap + stack) | 14.9 KiB / 11.3 KiB | 200k connections, default / low-memory configuration |
| Connection setup rate | 17k–20k/s | 200k connections |
| Soak test | Zero loss, no leaks | 10k connections for 30 minutes; 200k connections for 10 minutes |

All of the above are results over Unix sockets on an Apple M1 Max. **TCP measurements on a physical Linux machine and same-machine comparisons with other frameworks have not been done yet.** For the plan, see [Linux server test plan](results/2026-12-20-linux-plan.md).

## Scenarios

| Scenario | Test | Question it answers |
| --- | --- | --- |
| Ramp to find the knee | `TestBaselineRamp` | For a given connection count, how many deliveries per second the server can make at most |
| Connection scale | `TestLoadScale` | How many connections it can hold, how much memory per connection, and how fast connections are set up |
| Soak test | `TestBaselineSoak` | Whether messages are lost or resources leak when running continuously at half the knee rate |
| Connection churn | `TestBaselineChurn` | Whether sessions, goroutines and fds are reclaimed under heavy connect/disconnect, and whether long-lived connections are affected |
| Microbenchmark | `Benchmark*` | The cost of enqueueing, the write pool and the session table themselves, without the network |

In local tests the server is the test process (`GOMAXPROCS=4`) and the clients are child processes it starts (4 cores in total). Cross-machine tests use [`cmd/pulse-bench`](../cmd/pulse-bench), with the server and clients as separate processes.

## Metrics

| Metric | Meaning |
| --- | --- |
| Deliveries/s | Broadcasts per second × connection count |
| Arrival latency | From when the server starts a broadcast to when the client receives it; clock skew is subtracted across machines |
| Server write latency | From the start of the broadcast to when this message is written to the socket |
| Drain time | From the start of the broadcast to when all sessions have finished writing this round. Exceeding the broadcast interval means the server is falling behind |
| CPU per delivery | Server CPU time ÷ number of deliveries |
| Memory per connection | `(HeapInuse + StackInuse) ÷ connection count` with all connections online. RSS on macOS is pushed down by the memory compressor, so it is not used |

For the knee criteria, see [Load test environment variables](../docs/reference/load-test-env.md#testbaselineramp-finding-the-knee). After a hit, the same step is rerun once; it counts as the knee only if both runs hit.

## Measurement pitfalls

- **macOS loopback TCP measures the kernel, not the component**. Packet reception on lo0 is handled by a single kernel thread, which tops out at about 85k–200k packets per second, while the server uses only about 1 core. To measure component capacity on macOS, use `LOAD_NET=unix`. Multiple virtual NICs do not get around this, because all packets destined for a local address go through lo0.
- **At large connection counts the client often hits its limit first**. When each client process has 1 core to receive messages for tens of thousands of connections, arrival latency mostly reflects the client. Use server write latency and drain time to tell them apart.
- **At large connection counts, arrival p99 cannot be judged against a fixed value such as 50 ms**. A single full broadcast already requires N writes; see [Performance characteristics](../docs/understanding/performance.md#full-broadcast-latency-is-set-by-the-total-fan-out). Relax `LOAD_SLO_P99` according to the connection count.
- **p99 near the knee can vary by up to 2×**. The tables give ranges. The knee itself can be pinned down to a single rate step.
- **VM bridged networking stalls the whole VM**. UTM/QEMU vmnet bridging freezes under a sustained load of about 50k packets per second, so the server limit cannot be measured.

## Results

Sorted by date, newest first. Each result states the environment, the code version, and whether it has been superseded by later results.

| Date | Result | Environment | Status |
| --- | --- | --- | --- |
| 2026-12-21 | [200k connections: comprehensive evaluation](results/2026-12-21-macos-200k.md) | M1 Max, Unix socket | Current |
| 2026-12-21 | [Knees from 10k to 100k connections, 30-minute soak test](results/2026-12-21-macos-10k-100k.md) | M1 Max, Unix socket | Current |
| 2026-12-21 | [Microbenchmarks](results/2026-12-21-microbench.md) | M1 Max | Current |
| 2026-12-20 | [Local capacity: TCP loopback limit and Unix knee](results/2026-12-20-macos-capacity.md) | M1 Max, TCP and Unix socket | Current |
| 2026-12-20 | [Small-scale Linux VM](results/2026-12-20-linux-vm.md) | UTM, Ubuntu 24.04 arm64 | Historical: issues such as the session snapshot race were fixed afterwards |
| 2026-12-20 | [Linux server test plan](results/2026-12-20-linux-plan.md) | Ubuntu 24.04 | Pending |

## Files

| File | Purpose |
| --- | --- |
| [server-tune.sh](server-tune.sh) | Kernel parameters for the Ubuntu 24.04 load test machine, changed at runtime only: `sudo sh bench/server-tune.sh apply\|revert\|status` |
| [results/](results/) | Result summaries |
