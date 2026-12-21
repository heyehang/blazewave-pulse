# 版本变化

[English](CHANGES.md) | 中文

## 未发布

基于 `15d882d`。需要 BlazeWave v2.0.1 及以上（`AcceptOptions.Init`、`Conn.WriteFrame(s)`、`Conn.SetWriteDeadline`、`Conn.WriteParts`）。

### 新增

- `Config.ReadBufferSize`（默认 4096）：每条连接常驻的读缓冲大小。
- `Config.DiscardRequest`：会话不再保留握手的 `*http.Request`，每连接少约 1.6 KiB。
- `SessionConfig.WriteStallLimit`（默认 30 s）：一次写阻塞超过这个时间的会话会被关闭，入队返回 `ErrWriteStalled`。
- `RingConfig.MaxRingSize`（默认 1024）：出站队列从 `RingSize` 按需翻倍到这个上限，空了缩回。
- `Stats()`：会话数、`RingFull`、`RingGrow`、`WriteErrors`、`WriteStalled`。
- `Stop()`：关闭所有会话，等写出收尾，停止写池和自建的 `RingPool` 定时器。
- `ErrWriteStalled`。

### 变化

- **模块路径改为 `github.com/heyehang/blazewave-pulse/v2`**（原为 `heyehang/blazewave-pulse`），可以用 `go get` 安装。import 需要更新，包名仍是 `blazewavepulse`。BlazeWave 改为从 `github.com/heyehang/blazewave/v2` 导入。
- **广播共享一份编码好的帧**。所有目标会话的出站队列指向同一个引用计数缓冲；256 会话一次广播约分配 1.3 KB，和载荷大小无关。
- **写由共享 worker 完成**。会话不再各有一个写 goroutine；`GOMAXPROCS × 16` 个 worker（64–256）每次最多合并 16 帧 / 64 KiB 写出，慢写会话转给单独的 8 个 worker。
- **超过 64 个会话的广播并行入队**，按 `GOMAXPROCS` 分块。
- **会话表增删 O(1)**。全量快照只在广播时按需重建；tag 广播走反向索引，跨 tag 去重。
- **回调注册改为写时复制**：分发时无锁、不拷贝；可以在运行中注册。
- **会话在读循环启动前登记**（通过 BlazeWave 的 `DynamicPools.Init`），连接后立即到达的消息不再丢失。
- `Ring` 改为加锁的环形队列：删除 `RingBufferInterface` 以及 `Ring.Get` / `GetAdv` / `Set` / `SetAdv`，新增 `NewGrowingRing`、`Push`、`Release`、`Grows`。**不兼容**：直接使用过 `Ring` 的代码需要修改。
- 默认读缓冲从 8 KiB 降到 4 KiB；写缓冲改为只在通用写路径上临时借用（BlazeWave 侧改动）。

### 修复

- 会话快照在锁外重建，交错时旧快照覆盖新快照，新会话永久收不到广播。
- 连接在会话登记前断开时，会话永久泄漏。
- `Stop()` 后写池提前启动的约 170 个 goroutine 泄漏。
- 自建 `RingPool` 的心跳定时器不随实例关闭，每个实例泄漏 64 个 goroutine 和约 10 MB。
- `nextPowerOfTwo` 把 2 的幂翻倍，分桶数翻倍、切片池从未命中。
- 写池懒初始化与慢写巡检之间的数据竞争。
- 批量写数组逃逸到堆，每会话每条消息多分配约 2.5 KB。
- **`Proto.ReadBinary` 没有检查 `packLen` 是否超过收到的字节数**，客户端发来 `packLen` 大于实际长度（或小于 16）的消息会越界 panic，读循环里没有 `recover`，进程退出。现在返回 `ErrProtoPackLen`，连接按解析失败处理。
- `Config.Validate()` 在 `SessionConfig` 或 `RingConfig` 为 nil 时 panic。现在补上空结构并填默认值。
- 广播和定向发送方法传入 nil `proto` 会 panic。现在返回 `ErrMessageNil`。

### 已知问题

- 出站 body 不受 `MaxBodySize` 限制。
- 低速率下每条消息 CPU 是高速率的数倍，主要来自内核唤醒对端，见 [性能特性](docs/zh/understanding/performance.md#低速率时每条消息更贵)。
## 15d882d

初始版本。
