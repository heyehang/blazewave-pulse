# API

[English](../../reference/api.md) | 中文

包名 `blazewavepulse`。所有方法都可以在多个 goroutine 中并发调用。

## 构造与生命周期

| 方法 | 说明 |
| --- | --- |
| `New() *BlazeWavePulse` | 使用 `DefaultConfig()` 构造 |
| `NewBlazeWavePulse(config *Config, options ...BlazeWavePulseOption) *BlazeWavePulse` | 用指定配置构造，见 [配置](config.md) |
| `(*BlazeWavePulse) Stop()` | 关闭所有会话，等待它们的写出收尾，停止写 worker；Pulse 自建的缓冲池和定时器一并关闭。之后不能再用这个实例 |
| `(*BlazeWavePulse) GetConfig() *Config` | 返回配置的副本 |

## 接入连接

| 方法 | 说明 |
| --- | --- |
| `HandleRequest(w, r) error` | 完成 WebSocket 握手并登记会话，立即返回。握手失败时已向 `w` 写入错误响应 |
| `HandleRequestWithProperties(w, r, tags map[string]struct{}, metaData map[string]any) error` | 同上，同时给会话设置标签和元数据。`tags` 用于 `BroadcastToSessionTags`；`metaData` 可用 `Session.Get` 读取 |

会话在 BlazeWave 读循环启动之前就已登记，所以客户端握手后立刻发出的消息、立刻断开的连接，都能找到对应会话。

`OnConnect` 回调在会话登记之后执行。任一回调返回错误时，会话被删除并关闭连接，`HandleRequest*` 返回这个错误。

## 发送

| 方法 | 目标 | 说明 |
| --- | --- | --- |
| `Broadcast(ctx, proto) error` | 所有会话 | body 只拷贝一次 |
| `BroadcastOthers(ctx, proto, excludeKey) error` | 除 `excludeKey` 外的所有会话 | |
| `BroadcastToSessionTags(ctx, proto, tags...) error` | 带有任一标签的会话 | 同一会话只发一次；不传标签时什么也不做 |
| `BroadcastToSessionKeys(ctx, proto, keys, tags...) error` | 指定 key 的会话 | 传了标签时，只发给其中带有任一标签的会话；不存在的 key 跳过 |
| `SendToSessionKey(ctx, key, proto) error` | 一个会话 | key 不存在时返回 nil |
| `(*Session) SendBinary(ctx, ver, op, seq, body) error` | 这个会话 | 拷贝 body |

所有发送方法只是把消息放进会话的出站队列，不等写出完成。调用返回后，`proto.Body` 可以复用。`proto` 为 nil 时返回 `ErrMessageNil`，不发送。返回的错误是各会话错误的 `errors.Join`，见 [错误与统计](errors-and-stats.md)。

当前版本的发送方法不使用 `ctx`：入队不阻塞，也不会因 `ctx` 取消而中止。

## 事件回调

每个 `OnXxx` 可以调用多次、一次传多个回调，按注册顺序执行；前一个返回错误时，后面的不再执行。可以在服务运行中注册，对之后的事件生效。

| 方法 | 何时触发 |
| --- | --- |
| `OnConnect(func(ctx, *Session) error)` | 会话登记之后，`HandleRequest*` 返回之前 |
| `OnBinaryMessage(func(ctx, *Session, *Proto) error)` | 收到一条二进制消息并解码成功。同一条消息只解码一次，所有回调共享同一个 `*Proto` |
| `OnClose(func(ctx, *Session, code, reason) error)` | 对端发来 close 帧 |
| `OnDisconnect(func(ctx, *Session) error)` | 连接因断线、读错误、心跳超时、写出错或写停滞而关闭 |
| `OnError(func(ctx, *Session, err) error)` | 消息解码失败，或 `OnBinaryMessage` 回调返回错误 |
| `OnPing(func(ctx, *Session, payload) error)` | 收到 ping（pong 由 BlazeWave 自动回复） |
| `OnPong(func(ctx, *Session, payload) error)` | 收到 pong |

### 回调要注意的三件事

1. **`OnBinaryMessage` 或解码返回错误会关闭这条连接**：BlazeWave 先调用 `OnError`，然后关闭连接。只想记日志而不断开时，在回调里处理掉错误并返回 nil。
2. **`proto.Body` 和 `payload` 只在回调期间有效**：它们指向连接的读缓冲，下一条消息会覆盖。要保留就先拷贝。`Broadcast` 和 `SendBinary` 内部会拷贝，可以直接传。
3. **回调在连接的读循环里同步执行**：回调阻塞时，这条连接不会再读消息（包括 pong）。耗时操作放到别的 goroutine。

### 关闭时触发哪个回调

| 关闭来源 | `OnClose` | `OnDisconnect` |
| --- | --- | --- |
| 对端发 close 帧 | 触发 | 不触发 |
| 断线、读错误、心跳超时 | 不触发 | 触发 |
| 写出错、写停滞（`ErrWriteStalled`） | 不触发 | 触发 |
| 应用调用 `CloseSession` / `CloseAllSessions` / `ClearAllSessions` / `Stop` | 不触发 | 不触发 |
| 应用直接调用 `Session.Close()` | 不触发 | 触发 |

两种回调都在会话被移除之前执行，回调里仍能用 `session` 读元数据。

## 会话管理

| 方法 | 说明 |
| --- | --- |
| `GetSession(key) (*Session, bool)` | 按 key 查找 |
| `HasSession(key) bool` | |
| `GetSessionCount() int` | |
| `GetAllKeys() []string` | 新分配的切片 |
| `GetAllSessions() map[string]*Session` | 新分配的 map；大量会话时开销较大，不要在热路径上调用 |
| `GetSessionStats() []int` | 每个分桶的会话数 |
| `CloseSession(key)` | 移除并关闭一个会话 |
| `CloseAllSessions()` / `ClearAllSessions()` | 移除并关闭所有会话 |
| `Stats() Stats` | 会话数和出站计数器，见 [错误与统计](errors-and-stats.md) |

## Session

| 方法 | 说明 |
| --- | --- |
| `Key() string` | 建连时生成的唯一 key |
| `Tags() map[string]struct{}` | 建连时传入的标签。只读，不要修改 |
| `Request() *http.Request` | 握手请求；`DiscardRequest` 为 true 时返回 nil |
| `CreatedAt() time.Time` | |
| `Set(key, value)` / `Get(key)` / `MustGet(key)` / `UnSet(key)` | 会话级元数据，加锁，可并发访问 |
| `SendBinary(ctx, ver, op, seq, body) error` | 发给这个会话 |
| `Close()` | 关闭连接，可以重复调用。会话会在随后的断开回调里从表中移除 |

## Proto

```go
type Proto struct {
	Version   int32
	Operation int32
	Sequence  int32
	Body      []byte
}
```

| 方法 | 说明 |
| --- | --- |
| `Init(ver, op, seq, body)` | 设置字段并拷贝 body |
| `ReadBinary(payload) error` | 按 [线上协议](protocol.md) 解析，`Body` 指向 `payload`，不拷贝 |
| `Reset()` | 清空字段 |

`Version` 在线上只占 16 位。
