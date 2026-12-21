# 2026-12-21：微基准

[English](../../results/2026-12-21-microbench.md) | 中文

Apple M1 Max（10 核），macOS 15.8.3，Go 1.27.4，`GOMAXPROCS=10`。连接是空实现，测的是入队、写池和会话表本身。

```sh
go test -run '^$' -bench 'BroadcastFanout|BroadcastEnqueue|BroadcastTag|^BenchmarkSendBinary$|ManagerChurn|ManagerSnapshotAfterChurn' -benchmem .
```

| 基准 | ns/op | B/op | allocs/op |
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

要点：

- 广播的分配和载荷大小无关（64 B 和 4 KiB 相同），和会话数也基本无关。
- 会话表增删和会话数无关，零分配。快照重建只在广播时按需发生，50 万会话约 4.7 ms。
- tag 广播的分配随命中数增长，来自每次新建的去重集合。

BlazeWave 层的微基准见 [BlazeWave bench](https://github.com/heyehang/blazewave/blob/main/bench/zh/README.md)。
