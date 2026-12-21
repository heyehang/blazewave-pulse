# Run load tests

English | [中文](../zh/how-to/run-load-tests.md)

This page gives the commands to reproduce the load tests locally or on a Linux server. For what each scenario means and past results, see [bench/](../../bench/README.md); for the full list of environment variables, see [Load test environment variables](../reference/load-test-env.md).

All load test code is behind the `load` build tag, so a plain `go test` does not compile it.

## Microbenchmarks (no connections)

```sh
go test -run '^$' -bench 'BenchmarkBroadcastFanout|BenchmarkSendBinary|BenchmarkManagerChurn' -benchmem -benchtime=200ms .
```

## Local load tests (server and clients on the same machine)

The server is the test process itself, and the clients are subprocesses it starts. Loopback TCP on macOS hits the kernel limit at 200k–400k packets per second, so use Unix sockets when measuring component capacity:

```sh
export LOAD_NET=unix
```

### Find the knee

```sh
LOAD_NET=unix LOAD_CLIENTS=2 LOAD_RAMP_CONNS=1024,4096 \
  go test -tags load -count=1 -timeout 30m -run '^TestBaselineRamp$' -v .
```

For each connection-count level, the rate increases from low to high; once a knee rule fires, the run is repeated once to confirm, then it moves to the next level. The `knee conns=... reason=...` line in the log is the result.

### Connection scale

```sh
LOAD_NET=unix LOAD_CLIENTS=4 LOAD_DIAL_CONCURRENCY=256 LOAD_SCALE_CONNS=200000 LOAD_SCALE_ROUNDS=5 \
  go test -tags load -count=1 -timeout 60m -run '^TestLoadScale$' -v .
```

The `scale_summary` line gives the connection setup time and the heap and stack per connection.

### Soak test

```sh
LOAD_NET=unix LOAD_CLIENTS=2 LOAD_SOAK_CONNS=10000 LOAD_SOAK_RATE=20 LOAD_SOAK=30m LOAD_SOAK_WINDOW=30s \
  go test -tags load -count=1 -timeout 60m -run '^TestBaselineSoak$' -v .
```

The `soak drift` lines give the change between the first and last thirds and the troughs. Check whether the troughs rise; do not look only at the median, because the GC sawtooth makes the median swing back and forth.

### Connection churn

```sh
LOAD_NET=unix LOAD_CLIENTS=4 LOAD_CHURN_STEADY=200000 LOAD_CHURN_BROADCAST_RATE=1 \
  LOAD_CHURN_SECONDS=60 LOAD_CHURN_RATE=1000 LOAD_CLIENT_TIMEOUT=900s \
  go test -tags load -count=1 -timeout 60m -run '^TestBaselineChurn$' -v .
```

## System limits to raise before large connection counts

macOS (reset after reboot):

```sh
sudo sysctl -w kern.maxfiles=1048576 kern.maxfilesperproc=524288 kern.ipc.somaxconn=4096
```

Linux:

```sh
sudo sh bench/server-tune.sh apply      # changes runtime settings only; revert restores them
ulimit -n 2097152
```

## Multiple processes and machines: `pulse-bench`

The server, clients, and connection churn run as separate processes that can be placed on different machines, with cross-machine clock correction:

```sh
go build -tags load -o pulse-bench ./cmd/pulse-bench

# server machine
taskset -c 0-7 ./pulse-bench server -procs 8 -addr 0.0.0.0:8080 -ctl 0.0.0.0:8081

# client machine (coordinator); use IP addresses
./pulse-bench run -ctl http://<server-IP>:8081 -url ws://<server-IP>:8080/ \
  -conns 50000 -clients 8 -client-procs 2 \
  -rates 10,20,50,100,200,400 -seconds 30 -confirm 1 -out l2.jsonl
./pulse-bench report l2.jsonl
```

`-remote "ssh -T <host> /path/pulse-bench"` places client processes on other machines. Add `-h` to each mode to list all of its flags.

## Notes

- Sandboxes in tools such as Cursor reject `bind` on Unix sockets, so run outside the sandbox.
- `load` builds keep timing samples in memory, so RSS is only comparable between `load` builds; for per-connection memory, use `heapInuse` and `stack` from the log.
- The macOS memory compressor can make RSS smaller than heap plus stack, so RSS is not reliable on macOS.
