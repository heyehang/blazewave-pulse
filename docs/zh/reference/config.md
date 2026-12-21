# 配置

[English](../../reference/config.md) | 中文

`Config` 传给 `NewBlazeWavePulse`。传 nil 或用 `New()` 时使用 `DefaultConfig()`。构造时会调用 `Validate()`，把不合法的值改成默认值，不会返回错误。

建议从 `DefaultConfig()` 开始改。直接写 `&Config{...}` 字面量也可以：`SessionConfig` 或其中的 `RingConfig` 为 nil 时，`Validate()` 会补上空结构，再按下文把各字段填成默认值。

```go
cfg := blazewavepulse.DefaultConfig()
cfg.ReadBufferSize = 2048
pulse := blazewavepulse.NewBlazeWavePulse(cfg)
```

## Config

| 字段 | JSON | 默认 | 说明 |
| --- | --- | --- | --- |
| `BucketCount` | `bucket_count` | 32 | 会话表分桶数。不是 2 的幂时向上取整到 2 的幂 |
| `HeartbeatInterval` | `heartbeat_interval` | 8 s | 发 ping 的间隔。0 表示关闭心跳；负数改为 8 s |
| `HeartbeatTimeout` | `heartbeat_timeout` | 10 s | 从发出 ping 起，这么久没收到 pong 或任何数据就关闭连接。负数改为 10 s |
| `ReadBufferSize` | `read_buffer_size` | 4096 | 每条连接常驻的读缓冲，字节。更大的帧照样能读完。用 `WithBlazeWavePulsePool` 传入自己的池时不生效 |
| `DiscardRequest` | `discard_request` | false | 为 true 时会话不保留握手的 `*http.Request`，每连接约省 1.5 KiB；`Session.Request()` 返回 nil |
| `SessionConfig` | `session_config` | 见下 | 会话配置 |

## SessionConfig

| 字段 | JSON | 默认 | 说明 |
| --- | --- | --- | --- |
| `WriteStallLimit` | `write_stall_limit` | 30 s | 一次写阻塞超过这个时长后，新消息返回 `ErrWriteStalled`，会话被关闭 |
| `RingConfig` | `ring_config` | 见下 | 每会话出站队列 |
| `WriteLoopSleepDuration` | `write_loop_sleep_duration` | 100 µs | **已不起作用**，只为兼容保留：会话不再有自己的写循环 |

## RingConfig

| 字段 | JSON | 默认 | 说明 |
| --- | --- | --- | --- |
| `RingSize` | `ring_size` | 7（取整为 8） | 每会话出站队列的初始槽数，向上取 2 的幂 |
| `MaxRingSize` | `max_ring_size` | 1024 | 队列满时按 2 倍扩容的上限。到上限后新消息返回 `ErrRingFull`。小于 `RingSize` 时改为 `RingSize` |

## 构造选项

| 选项 | 说明 |
| --- | --- |
| `WithBlazeWavePulseServer(*blazewave.Server)` | 使用你自己构造的 BlazeWave `Server`（例如要设置 `OriginPatterns`、压缩）。此时 `HeartbeatInterval` / `HeartbeatTimeout` 不会作用到这个 Server，请用 `blazewave.WithServerHeartbeatInterval/Timeout` 自己设置 |
| `WithBlazeWavePulsePool(*pool.RingPool)` | 使用你自己的读写缓冲池和定时器分片。此时 `ReadBufferSize` 不生效；Pulse 不负责关闭这个池 |
| `WithBlazeWavePulseManager(...)` | 仅测试使用 |

## 固定值

这些值写在代码里，不能配置：

| 名称 | 值 | 说明 |
| --- | --- | --- |
| `MaxBodySize` | 4096 B | 入站 body 上限。出站目前**不检查** |
| 串行广播上限 | 64 个会话 | 目标会话不超过 64 个时在调用方 goroutine 里串行入队，更多时按 `GOMAXPROCS` 分段并行 |
| 主写 worker | `GOMAXPROCS × 16`，介于 64 和 256 之间 | 共享的写出 worker |
| 慢写 worker | 8 | 一次写超过 1 s 的会话之后改由它们写 |
| 慢写判定 | 1 s | 一次写超过这么久，会话被标记为慢 |
| 慢写巡检周期 | 5 ms | 只在有写进行中时运行 |
| 合并写出 | 每次最多 16 帧或 64 KiB | 同一会话已排队的帧合成一次系统调用 |
