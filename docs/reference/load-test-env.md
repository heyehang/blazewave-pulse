# Load test environment variables

English | [中文](../zh/reference/load-test-env.md)

Tests under the `load` tag read scale and duration from environment variables. For example commands, see [Running load tests](../how-to/run-load-tests.md).

The server is fixed at `GOMAXPROCS=4`. The client side has 4 cores in total, split evenly among `LOAD_CLIENTS` child processes.

## General

| Variable | Default | Description |
| --- | --- | --- |
| `LOAD_NET` | TCP | When set to `unix`, the server and clients use a Unix socket, which avoids the kernel limits of local loopback TCP |
| `LOAD_CLIENTS` | 1 | Number of client child processes K; each process gets `GOMAXPROCS = 4 / K` |
| `LOAD_DIAL_CONCURRENCY` | 64 | Number of concurrent dials per client process |
| `LOAD_CLIENT_TIMEOUT` | 90 s | Overall timeout for a client process |
| `LOAD_HEARTBEAT` | 0 (disabled) | Server heartbeat interval |
| `LOAD_READ_BUFFER` | 0 (uses the default 4096) | Server `ReadBufferSize` |
| `LOAD_DISCARD_REQUEST` | Empty | When set to `1`, the server uses `DiscardRequest = true` |
| `LOAD_TARGET_HOSTS` | Empty | Comma-separated server addresses. Client process i connects to address i (modulo the count), and the server listens on `0.0.0.0` |
| `LOAD_LISTEN_HOST` | `127.0.0.1` | Server listen address (when `LOAD_TARGET_HOSTS` is not set) |
| `LOAD_BIND_HOST` | Empty | Source address that clients bind to when dialing |
| `LOAD_HEAPPROFILE` | Empty | While all clients are still connected, writes the server heap profile to this path |
| `LOAD_CLIENT_CPUPROFILE` | Empty | Path prefix for client CPU profiles; the process ID is appended to the file name |

## `TestBaselineRamp`: finding the knee

| Variable | Default | Description |
| --- | --- | --- |
| `LOAD_RAMP_CONNS` | `256,1024,4096` | Connection count steps |
| `LOAD_RAMP_RATES` | `20,50,100,150,200,300,400,500,600,800` | Broadcasts-per-second steps |
| `LOAD_RAMP_PAYLOAD` | 64 | Payload size in bytes |
| `LOAD_RAMP_SECONDS` | 5 | Duration of each step |
| `LOAD_SLO_P99` | 50 ms | Target for arrival p99. With large connection counts a single fan-out already takes hundreds of milliseconds, so relax it according to the connection count |

The knee reason is determined by checking the table below in order; the first match is the result. "Budget" means the server's 4 cores, that is, 400%. After a match, the step is rerun once unchanged, and it counts as the knee only if both runs match.

| Reason | Condition |
| --- | --- |
| `loss` | Some messages were not delivered |
| `server_behind` | Drain p90 exceeds the broadcast interval, and either drain p50 exceeds half the interval or arrival p99 exceeds the SLO; server CPU is at least 200% |
| `io_bound` | Same as above, but server CPU is below 200%: the server is waiting on the kernel or transport, not running slow code |
| `cpu_saturated` | Server CPU is above 360% |
| `client_bound` | Arrival p99 exceeds the SLO, but server write p99 is below a quarter of the SLO and CPU is below 200%: the clients cannot receive fast enough, which is a limit of the load test rig |
| `slo` | Arrival p99 exceeds the SLO |

## `TestLoadScale`: connection scale

| Variable | Default | Description |
| --- | --- | --- |
| `LOAD_SCALE_CONNS` | `10000` | Connection count steps, comma-separated |
| `LOAD_SCALE_ROUNDS` | 3 | Number of broadcast rounds after connecting; each round waits for outbound to drain |

## `TestBaselineSoak`: soak test

| Variable | Default | Description |
| --- | --- | --- |
| `LOAD_SOAK_CONNS` | 1024 | Number of connections |
| `LOAD_SOAK_RATE` | 20 | Broadcasts per second |
| `LOAD_SOAK_PAYLOAD` | 64 | Payload size in bytes |
| `LOAD_SOAK` | 1 min | Total duration |
| `LOAD_SOAK_WINDOW` | 10 s | Sampling window |
| `LOAD_SOAK_SAMPLE_EVERY` | 100 | Clients record the arrival latency once every this many messages |

## `TestBaselineChurn`: connection churn

| Variable | Default | Description |
| --- | --- | --- |
| `LOAD_CHURN_STEADY` | 1024 | Number of steady connections |
| `LOAD_CHURN_BROADCAST_RATE` | 20 | Broadcasts per second to the steady connections |
| `LOAD_CHURN_RATE` | 200 | Churn connections opened per second; half close normally and half drop abruptly |
| `LOAD_CHURN_HOLD` | 500 ms | How long each churn connection is held |
| `LOAD_CHURN_SECONDS` | 20 | Duration of the churn |
| `LOAD_CHURN_TAIL_SECONDS` | 5 | How long to keep observing after the churn ends |

## Internal use

`LOAD_URL`, `LOAD_N`, `LOAD_EXPECT`, `LOAD_SLOW`, `LOAD_SAMPLE_EVERY`, `LOAD_UNIX_PATH`, `PULSE_LOAD_CLIENT`, and `PULSE_LOAD_CHURN` are passed from the test process to the client child processes. You do not need to set them manually.
