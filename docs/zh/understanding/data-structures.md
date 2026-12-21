# 数据结构

[English](../../understanding/data-structures.md) | 中文

本页讲 Pulse 的核心结构之间的关系、一份广播帧的生命周期、会话的写状态机和锁。各结构在什么时序下被使用，见 [架构与时序](architecture.md)。

## 总览

```mermaid
classDiagram
    direction LR
    class BlazeWavePulse {
        server *blazewave.Server
        manager *manager
        pool *pool.RingPool
        config *Config
        engine *outboundEngine
        stats *runtimeStats
        loopIndex atomic.Int32
        handlers atomic.Pointer~pulseHandlers~
    }
    class manager {
        buckets []*bucket
        bucketMask int
        count atomic.Int32
        snapshot atomic.Pointer
        tags map[string]set of Session
        tagMu RWMutex
        mu Mutex
    }
    class bucket {
        sessions map[string]*Session
        mu RWMutex
    }
    class Session {
        key string
        conn ConnInterface
        outbound *Ring
        engine *outboundEngine
        writeState atomic.Uint32
        writeStarted atomic.Int64
        slow atomic.Bool
        deadlineArmed atomic.Bool
        sendMu Mutex
        done / exited chan
        tags / metaData map
        frameWriter / framesWriter / deadlineConn
    }
    class Ring {
        data []outFrame
        rp / wp / num / mask
        initNum / maxNum
        pool *ringSlotPool
        mu Mutex
    }
    class outFrame {
        buf *refBuf
        n int32
        queuedAt int64
    }
    class refBuf {
        alloc []byte
        refs atomic.Int32
        class int8
    }
    class bufPool {
        free [12] list of refBuf
    }
    class ringSlotPool {
        free map[int] list of slot arrays
    }
    class outboundEngine {
        main *writePool
        slow *writePool
        inFlight atomic.Int32
        watching bool
    }
    class writePool {
        workers int
        queue chan *Session
        overflow []*Session
        current []atomic.Pointer
        ready atomic.Bool
    }
    class writeScratch {
        frames [16]outFrame
        wires [16][]byte
    }
    class blazewaveConnAdapter {
        conn *blazewave.Conn
    }
    class runtimeStats {
        ringFull / ringGrow
        writeErrors / writeStalled
    }

    BlazeWavePulse *-- manager
    BlazeWavePulse *-- outboundEngine
    BlazeWavePulse *-- runtimeStats
    manager *-- bucket : 32 个，key 哈希定位
    bucket o-- Session : 主表
    manager o-- Session : snapshot 和 tag 索引是同一批指针
    Session *-- Ring
    Session --> blazewaveConnAdapter : conn
    Session --> outboundEngine : submit
    Session --> runtimeStats
    Ring *-- outFrame
    Ring --> ringSlotPool : 槽数组借还
    outFrame --> refBuf : 每个会话持一个引用
    refBuf ..> bufPool : 引用归零回收
    outboundEngine *-- writePool : main / slow
    writePool o-- Session : 队列里是待写会话
    writePool ..> writeScratch : 每个 worker 一份
```

关系要点：

- **会话有三处索引**：`bucket.sessions` 是主表，按 key 查找用它；`manager.snapshot` 是全量会话切片，`Broadcast` 和 `Range` 用它；`manager.tags` 是 tag 到会话集合的反向索引，`BroadcastToSessionTags` 用它。`Put` / `Delete` 时更新主表和 tag 索引，并把 `manager.version` 加一；快照按需重建：`Broadcast` / `Range` 发现快照版本落后时，在 `manager.mu` 下重建一次。所以建连和断连是 O(1)，O(N) 的重建只在两次广播之间有变动时发生，每次广播最多一次（50 万会话约 4.6 ms，相对一次 50 万扇出可以忽略）。
- **一份广播只编码一次**，见下一节。
- **写不占会话 goroutine**。会话只有在 `Ring` 非空时才进 `writePool.queue`，由共享 worker 写出。
- **`Session.conn` 是接口**。生产环境是 `blazewaveConnAdapter`；`bindConn` 会探测它是否实现 `WriteFrames`（批量写）和 `SetWriteDeadline`（慢写处理）。

## 一份广播只编码一次

`encodeBroadcastFrame` 把 WebSocket 帧头、16 字节业务头和 body 写进一个 `refBuf`。每个目标会话的 `Ring` 里放的是指向同一个 `refBuf` 的 `outFrame`，靠引用计数决定何时回收。所以广播给 N 个会话，编码和内存都是一份，每个会话只多一次原子加和一个环槽位。

一个 `refBuf` 里就是可以直接写到套接字的服务端帧：

```text
+--------------------+-----------+------------+---------+--------+--------+---------+
| WS 帧头 2/4/10 B   | packLen 4 | headerLen 2| ver 2   | op 4   | seq 4  | body    |
| 0x82 + 长度        | 16+len    | 固定 16    | 低 16 位 |        |        |         |
+--------------------+-----------+------------+---------+--------+--------+---------+
                     |<------------- 16 字节业务头（大端）------------->|
```

入站方向由 `Proto.ReadBinary` 解析同样的 16 字节头，body 上限 `MaxBodySize`（4 KiB）；出站编码不检查这个上限。

## `refBuf` 的引用计数

| 时刻 | 操作 | refs 变化 |
| --- | --- | --- |
| `encodeBroadcastFrame` | `bufPool.acquire`，按 64 B – 128 KiB 分 12 级取空闲缓冲，超过 128 KiB 直接分配且不回收 | 置为 1（广播调用方持有） |
| 每个会话 `enqueueSharedFrame` | `retainRef`，`Ring.Push` 成功即把引用交给环 | +1；入队失败立即 −1 |
| worker 写完一批 | 对批内每帧 `releaseRef` | 每帧 −1 |
| 会话关闭，`Ring.Release` / `dropQueuedLocked` | 对还在队列里的帧 `releaseRef` | 每帧 −1 |
| 广播调用方遍历完所有会话 | `releaseRef` | −1 |
| 归零 | 放回 `bufPool.free[class]` | — |

`SendBinary` / `SendToSessionKey` 单发时，调用方的那个引用直接交给环，不再另外 retain。

## 会话写状态机

```mermaid
stateDiagram-v2
    [*] --> Idle: newSession
    Idle --> Queued: wake() CAS，engine.submit
    Queued --> Running: worker runQueuedWrites CAS
    Running --> Idle: 写完一轮 CAS；环里又有帧则再 wake
    Running --> Running: drainWrites 循环 take ≤16 帧 / ≤64 KiB
    Idle --> Closed: stopLoop Swap，直接 finishExit
    Queued --> Closed: stopLoop Swap，再 submit 一次让 worker 收尾
    Running --> Closed: 看到 done 或 CAS 失败，finishExit
    Closed --> [*]: finishExit：Ring.Release，close(exited)
```

`wake()` 只在 `Idle` 时提交，所以同一个会话在队列里最多出现一次，也最多只有一个 worker 在写它。

## 锁和原子量

| 名称 | 保护什么 |
| --- | --- |
| `manager.mu` | 串行化 `Put` / `Delete` / `Clear`，让分桶、计数、tag 索引和快照一起变；加锁顺序在 `bucket.mu`、`tagMu` 之前 |
| `bucket.mu` | 分桶 map |
| `manager.tagMu` | tag 反向索引 |
| `manager.snapshot`（原子指针）+ `manager.version` | 全量会话切片，版本一致时读者无锁；版本落后时读者在 `manager.mu` 下重建 |
| `Session.sendMu` | 入队：停滞判断、`Ring.Push`、`wake` 串行 |
| `Ring.mu` | 读写指针、扩缩容；`take` 在锁内拷出一批，锁外写 |
| `Session.writeState`（原子量） | 写状态机 |
| `writePool.overflowMu` | 提交队列满时的溢出列表 |
| `bufPool.mu` / `ringSlotPool.mu` | 进程级空闲表 |
| `BlazeWavePulse.handlerMu` | 只串行化注册；分发读原子快照 `handlers`，不加锁不拷贝 |

## 每条连接占用什么

数值来自 20 万连接实测（Go 1.27，64 位），见 [性能特性](performance.md#每连接内存)。

| 资源 | 大小 | 何时占用 | 可调 |
| --- | --- | --- | --- |
| 读 goroutine 的栈 | 约 4 KiB | 连接存活期间一直占用 | 阶段二（事件驱动读）才能去掉 |
| `bufio.Reader` 读缓冲 | 默认 4 KiB | 一直占用 | `ReadBufferSize` |
| 握手的 `*http.Request` 及其头部 | 约 1.6 KiB | 默认在会话存活期间保留 | `DiscardRequest = true` 后释放 |
| `Session`、BlazeWave `Conn`、`Ring`（初始 8 槽）、分桶 map 项 | 约 5 KiB（堆的其余部分） | 一直占用 | — |
| BlazeWave 的消息缓冲 `eventReadBuf` | 收到过的最大消息大小 | 按需增长，不缩回 | 限制入站消息大小 |
| 写缓冲 `bw` | 8 KiB | 只在通用写路径（控制帧、压缩）期间从 `RingPool` 借，写完归还；广播走的直写路径不用 | — |
| 出站帧 | 共享，不按连接计 | 在环里排队期间 | — |
| 写 goroutine | 0 | 写由共享 worker 完成 | `WriteWorkers` 等常量 |

合计：默认配置约 14.9 KiB（堆约 10.9 KiB + 栈约 4 KiB），低内存配置（`ReadBufferSize = 2048` 加 `DiscardRequest`）约 11.3 KiB。内核侧每条 TCP 连接另需约 3–5 KiB。
