# 2026-12-20: Linux server test plan

English | [中文](../zh/results/2026-12-20-linux-plan.md)

> Status: pending. Nothing has been measured over TCP on a physical Linux machine yet.

## Why a Linux server is needed

Everything that can be measured on macOS has been measured. The remaining questions are all blocked by macOS itself:

1. **Local TCP throughput is capped by the kernel**. lo0 has only one kernel thread doing delivery, the knee lies between 205k and 410k/s, and adding virtual NICs does not help. Linux loopback runs the softirq on the sender's CPU, so same-machine TCP can measure the component itself.
2. **Local TCP connection scale is limited**. Each source address has only 16,384 ephemeral ports. Linux can widen the port range to 1024–65535, and the whole 127.0.0.0/8 range is local, so multiple target addresses each get their own set of ports.
3. **Comparison with mainstream frameworks** must use the same test cases on the same Linux machine.

## Machine requirements

| Item | Minimum | Recommended | Notes |
| --- | --- | --- | --- |
| OS | Ubuntu 24.04 | Ubuntu 24.04, kernel 6.8 | Physical machine preferred; a VM needs dedicated vCPUs |
| CPU | 8 cores | 16 cores or more | Pin the server and clients to separate cores with `taskset` |
| Memory | 16 GB | 64 GB | The server needs about 15 KiB of Go heap plus stack per connection, plus 3–5 KiB in the kernel; a same-machine client needs about the same: about 10 GB in total for 200k connections, about 50 GB for 1,000k connections |
| Second machine | Not required | Better if available | Allows testing a real NIC |

Go does not need to be installed on the server: cross-compile the `go test -tags load -c` test binary and `cmd/pulse-bench` locally, then copy them over.

## Preparation

1. Record the environment: `lscpu`, `free -g`, `uname -r`, `lsmod | grep conntrack`, `ufw status`, `nproc`, NUMA topology.
2. Tune kernel parameters with `sudo sh server-tune.sh apply` ([server-tune.sh](../server-tune.sh), changed at runtime only; `revert` restores them), and check with `status`.
3. Smoke test: run 1024 connections × 20/s for 5 s and confirm everything is delivered.

## Test matrix

Core counts use a 16-core server as the example: 8 cores for the server, 8 cores for the clients.

### A. Same-machine TCP knee

- Connection counts 1024, 4096, 10k; rates 100, 200, 400, 600, 800, 1200/s; 10 s per step.
- Server `GOMAXPROCS` of 2, 4 and 8, to get per-core throughput and scalability.
- Collect `mpstat -P ALL 1` (to see which cores the softirqs land on), `pidstat -u -p <server> 1` and `ss -s` at the same time.
- Control group: run again on the same machine with `LOAD_NET=unix`.
- Done when: every connection step has a knee, and the cause is server CPU, not the kernel or the client.

### B. Connection scale

- 10k, 50k, 100k, 200k connections; if memory allows, also 500k and 1,000k.
- Run `TestLoadScale` first, then at each step run 10/s, 50/s and 100/s for 30 s each to find the knee.
- Spread clients across 127.0.0.1–127.0.0.8: pass multiple addresses to `pulse-bench run -url`, or set `LOAD_TARGET_HOSTS`.
- Done when: every step has 100% delivery; at 100k connections, report RSS, bytes per connection, connection setup rate and the knee.

### C. Soak test and connection churn

- Soak test: 10k connections, at 50% of the knee measured in A, 30 minutes, repeated 3 times.
- Connection churn: 10k long-lived, 500 connects and disconnects per second, 10 minutes.
- Done when: 100% delivery throughout; RSS, goroutines and fds show no sustained growth; everything returns to the starting point at the end.

### D. Standalone BlazeWave benchmarks

- `TestLoadEcho`, `TestLoadTransport`, `TestLoadScale` (BlazeWave repository, `load` tag).
- Add handshake rate and idle connection memory (10k and 100k idle connections).

### E. Comparison with mainstream frameworks

- Tool: [lesismal/go-websocket-benchmark](https://github.com/lesismal/go-websocket-benchmark), which already supports gorilla, gws, nbio, gobwas and fasthttp. A server adapter needs to be written for BlazeWave.
- Run all frameworks with the same configuration: 10k connections × 1 KiB echo, rate test, 100k-connection echo. Take the median of 3 runs per framework.
- Add a broadcast fan-out scenario: write a minimal full-broadcast server for each of gws and gorilla, and compare delivery throughput and arrival p99 with Pulse.

## Acceptance criteria (draft)

| Dimension | Criterion |
| --- | --- |
| Correctness | 100% delivery at every step, 0 write errors; no drift across 3 runs of the 30-minute soak test |
| Throughput | With 8 server cores, 10k connections, 64 B broadcasts and arrival p99 ≤ 50 ms, at least 1,000k deliveries/s |
| Scale | 100% delivery at 100k connections, RSS per connection ≤ 40 KiB, connection setup ≥ 5,000/s |
| Comparison | Echo TPS within ±10% of gorilla and gws; memory per connection no higher than gws |

After testing, run `sudo sh server-tune.sh revert` to restore the kernel parameters.
