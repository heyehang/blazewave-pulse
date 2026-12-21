# BlazeWave Pulse 微基准

`benchmark.sh` 运行模块里全部 `Benchmark`，并输出 CPU 和内存 profile。

```bash
go test -run '^$' -bench 'BroadcastFanout|BroadcastEnqueue|BroadcastTag|^BenchmarkSendBinary$|ManagerChurn' -benchmem .
```

最新结果见 [bench/results](../../bench/zh/results/2026-12-21-microbench.md)，怎么解读见 [bench/README.md](../../bench/zh/README.md)。
