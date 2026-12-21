# 错误与统计

[English](../../reference/errors-and-stats.md) | 中文

## 发送路径的错误

广播类方法把各会话的错误用 `errors.Join` 合并返回，用 `errors.Is` 判断。

| 错误 | 来源 | 含义 | 会话是否还在 |
| --- | --- | --- | --- |
| `ErrRingFull` | 入队 | 会话出站队列已扩到 `MaxRingSize` 仍然满，这条消息被丢弃 | 在 |
| `ErrWriteStalled` | 入队 | 这个会话当前的写已阻塞超过 `WriteStallLimit` | 已关闭 |

写出本身的错误（对端断开、写超时）不会返回给发送方：写 worker 遇到错误时关闭会话，计入 `Stats().WriteErrors`，并触发 `OnDisconnect`。

## 协议与其他错误

| 错误 | 含义 |
| --- | --- |
| `ErrProtoPackLen` | 入站消息不足 16 字节，或 `packLen` 越界 |
| `ErrProtoHeaderLen` | 入站消息的 `headerLen` 不是 16 |
| `ErrMessageNil` | `Proto.WriteConn`、广播或定向发送方法收到 nil `proto` |
| `ErrConnNil` | 会话没有绑定连接 |
| `ErrRingEmpty`、`ErrRingNil` | 内部使用 |
| `ErrInvalidBucketCount` | 保留，当前不会返回：非 2 的幂的分桶数会被自动取整 |

## Stats

`pulse.Stats()` 返回一份快照。计数器从实例创建起单调递增。

| 字段 | 含义 | 持续增长说明什么 |
| --- | --- | --- |
| `Sessions` | 当前会话数 | — |
| `RingFull` | 因 `ErrRingFull` 被丢弃的消息数 | 有客户端读得比你发得慢 |
| `RingGrow` | 出站队列扩容次数 | 出现过积压；偶尔增长是正常的 |
| `WriteErrors` | 因写出错被关闭的会话数 | 客户端异常断开或网络问题 |
| `WriteStalled` | 因 `ErrWriteStalled` 被拒的消息数 | 有客户端长时间完全不读 |

建议把这四个计数器按秒取差值接入监控。
