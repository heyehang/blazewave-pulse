# 广播与定向发送

[English](../../how-to/broadcast.md) | 中文

本页给出把一条消息发给全部、部分或单个会话的做法，以及发送失败时怎么处理。为什么一份广播只编码一次，见 [数据结构](../understanding/data-structures.md#一份广播只编码一次)。

## 发给所有会话

```go
p := &blazewavepulse.Proto{Version: 1, Operation: 1, Sequence: 1, Body: body}
err := pulse.Broadcast(ctx, p)
```

`Broadcast` 返回后，你可以立即复用或修改 `body`：载荷已经拷进一份共享帧。

## 发给除某个会话以外的所有会话

常用于“转发给其他人，不回给发送者”：

```go
pulse.OnBinaryMessage(func(ctx context.Context, s *blazewavepulse.Session, p *blazewavepulse.Proto) error {
	return pulse.BroadcastOthers(ctx, p, s.Key())
})
```

## 按标签发送

先在建连时给会话打标签，再按标签广播：

```go
http.HandleFunc("/ws", func(w http.ResponseWriter, r *http.Request) {
	tags := map[string]struct{}{"room:42": {}}
	meta := map[string]any{"uid": r.URL.Query().Get("uid")}
	_ = pulse.HandleRequestWithProperties(w, r, tags, meta)
})

pulse.BroadcastToSessionTags(ctx, p, "room:42")
```

传多个标签时，带有其中任意一个标签的会话都会收到，同一个会话只收一次。标签走反向索引，开销只和命中的会话数有关，与总会话数无关。

## 按会话 key 发送

```go
pulse.SendToSessionKey(ctx, key, p)                      // 一个会话
pulse.BroadcastToSessionKeys(ctx, p, []string{k1, k2})   // 一组会话
```

key 不存在的会话会被跳过，`SendToSessionKey` 此时返回 nil，不报错。`BroadcastToSessionKeys` 末尾还可以传标签，只发给这组 key 里带有其中任一标签的会话。

会话 key 由 Pulse 在建连时生成，用 `Session.Key()` 取得。要按自己的用户 ID 发送，在 `OnConnect` 里维护“用户 ID → 会话 key”的映射，或者把用户 ID 作为标签。

## 在回调里回复发送者

```go
pulse.OnBinaryMessage(func(ctx context.Context, s *blazewavepulse.Session, p *blazewavepulse.Proto) error {
	return s.SendBinary(ctx, 1, 2, p.Sequence, []byte("ack"))
})
```

`SendBinary` 会拷贝 body，返回后可以复用。

## 处理发送失败

广播类方法把各个会话的错误用 `errors.Join` 合并后返回。一个会话失败不会影响其他会话。

| 错误 | 含义 | 你应该做什么 |
| --- | --- | --- |
| `ErrRingFull` | 这个会话的出站队列已经扩到 `MaxRingSize` 仍然满了，消息被丢弃 | 对端读得太慢。可以忽略（会话还在），或者主动 `CloseSession`；持续出现时调大 `MaxRingSize` 或降低发送频率 |
| `ErrWriteStalled` | 当前这次写已经阻塞超过 `WriteStallLimit`，会话已被关闭 | 无需处理；对端会收到断开 |

`proto` 为 nil 时，广播和定向发送方法都直接返回 `ErrMessageNil`。

判断是否包含某类错误：

```go
if err := pulse.Broadcast(ctx, p); errors.Is(err, blazewavepulse.ErrRingFull) {
	metrics.Inc("ring_full")
}
```

全局计数见 `pulse.Stats()`，字段含义见 [错误与统计](../reference/errors-and-stats.md)。

## 大规模广播要注意

全量广播的耗时和连接数成正比。20 万连接时，一次广播要写 20 万次，在 4 核上约 0.5 s 才能写完。需要更低延迟时，按房间或分组用标签发送，不要每次都发给所有人。细节见 [性能特性](../understanding/performance.md#全量广播的延迟由扇出总量决定)。
