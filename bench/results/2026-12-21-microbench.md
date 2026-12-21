# 2026-12-21: Microbenchmarks

English | [中文](../zh/results/2026-12-21-microbench.md)

Apple M1 Max (10 cores), macOS 15.8.3, Go 1.27.4, `GOMAXPROCS=10`. Connections are no-op implementations, so this measures enqueueing, the write pool and the session table themselves.

```sh
go test -run '^$' -bench 'BroadcastFanout|BroadcastEnqueue|BroadcastTag|^BenchmarkSendBinary$|ManagerChurn|ManagerSnapshotAfterChurn' -benchmem .
```

| Benchmark | ns/op | B/op | allocs/op |
| --- | --- | --- | --- |
| `BroadcastFanout/sessions_32/payload_64` | 7,165 | 49 | 1 |
| `BroadcastFanout/sessions_32/payload_4096` | 8,213 | 58 | 1 |
| `BroadcastFanout/sessions_256/payload_64` | 234,399 | 1,277 | 23 |
| `BroadcastFanout/sessions_256/payload_4096` | 250,163 | 1,278 | 23 |
| `BroadcastEnqueue/sessions_1000` | 732,648 | 1,308 | 23 |
| `BroadcastEnqueue/sessions_10000` | 6,286,240 | 1,965 | 26 |
| `BroadcastTag/sessions_10000_hits_100` | 113,811 | 7,837 | 37 |
| `BroadcastTag/sessions_100_hits_100` | 96,898 | 7,836 | 37 |
| `BroadcastTag/sessions_10000_hits_10000` | 6,180,088 | 903,331 | 120 |
| `SendBinary` | 165.6 | 0 | 0 |
| `ManagerChurn/sessions_10000` | 76.01 | 0 | 0 |
| `ManagerChurn/sessions_100000` | 85.39 | 0 | 0 |
| `ManagerChurn/sessions_500000` | 82.97 | 0 | 0 |
| `ManagerSnapshotAfterChurn/sessions_10000` | 73,037 | 81,952 | 2 |
| `ManagerSnapshotAfterChurn/sessions_100000` | 636,928 | 802,848 | 2 |
| `ManagerSnapshotAfterChurn/sessions_500000` | 4,662,921 | 4,005,920 | 2 |

Key points:

- Broadcast allocations are independent of payload size (the same for 64 B and 4 KiB) and largely independent of session count.
- Adding and removing sessions in the session table is independent of session count, with zero allocations. Snapshot rebuilds happen only on demand at broadcast time, taking about 4.7 ms for 500k sessions.
- Tag broadcast allocations grow with the number of hits, coming from the deduplication set created for each call.

For BlazeWave-level microbenchmarks, see [BlazeWave bench](https://github.com/heyehang/blazewave/blob/main/bench/README.md).
