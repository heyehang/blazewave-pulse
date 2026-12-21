# BlazeWave Pulse benchmarks

`benchmark.sh` runs every `Benchmark` in the module and writes CPU and memory profiles.

```bash
go test -run '^$' -bench 'BroadcastFanout|BroadcastEnqueue|BroadcastTag|^BenchmarkSendBinary$|ManagerChurn' -benchmem .
```

Current numbers are in [bench/results](../../bench/results/2026-12-21-microbench.md); how to read them is in [bench/README.md](../../bench/README.md).
