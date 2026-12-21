# 架构与时序

[English](../../understanding/architecture.md) | 中文

本页讲 Pulse 由哪些部分组成、一条连接从建立到关闭经过哪些步骤。各结构的字段和锁见 [数据结构](data-structures.md)，底层 BlazeWave 的读写路径见 [BlazeWave 架构](https://github.com/heyehang/blazewave/blob/main/docs/zh/understanding/architecture.md)。

## 分层

```mermaid
flowchart TB
    App["应用：HTTP handler、OnBinaryMessage 等回调、Broadcast*"]
    subgraph Pulse["blazewave-pulse"]
        BWP["BlazeWavePulse<br/>入口、回调注册、Stats"]
        MGR["manager / bucket<br/>会话表、快照、tag 索引"]
        SES["Session<br/>状态机、慢写判定"]
        RING["Ring<br/>每会话出站队列"]
        ENG["outboundEngine / writePool<br/>共享写 worker、慢写 worker、巡检"]
        BUF["bufPool / ringSlotPool<br/>引用计数帧缓冲、槽数组空闲表"]
        AD["blazewaveConnAdapter"]
    end
    subgraph BW["blazewave"]
        SRV["Server + Event"]
        CONN["Conn<br/>读循环、WriteFrame(s)、心跳"]
        POOL["core/pool.RingPool<br/>读写缓冲、定时器分片"]
    end
    App --> BWP
    BWP --> MGR --> SES
    SES --> RING
    SES --> ENG
    RING --> BUF
    ENG --> SES
    SES --> AD --> CONN
    BWP --> SRV
    BWP --> POOL
    SRV --> CONN
```

| 文件 | 职责 |
| --- | --- |
| `blaze_wave_pulse.go` | `BlazeWavePulse`：构造、`HandleRequestWithProperties`、各种 `Broadcast*`、会话管理接口、`Stats`、`Stop` |
| `event.go` | 把 Pulse 回调挂到 `blazewave.Server` 的 `Event` 上；`dispatchClose` / `dispatchDisconnect` 摘除会话 |
| `manager.go` / `bucket.go` | 32 个（可配）FNV-1a 分桶；全量会话快照 `snapshot`；tag 反向索引 |
| `session.go` | `Session`：入队、写状态机、批量写出、慢写判定、关闭 |
| `ring.go` | `Ring`：加锁的环形队列，满时翻倍到上限，空时缩回初始大小 |
| `wire.go` / `protocol.go` / `const.go` | 帧编码（WebSocket 头 + 16 字节业务头 + body）、`Proto` 解析 |
| `bufpool.go` | `refBuf` 引用计数缓冲及其分级空闲表；`ringSlotPool`；`sessionSlicePool` |
| `write_pool.go` | `outboundEngine`、`writePool`、慢写巡检 |
| `conn.go` | `blazewaveConnAdapter`：把 `*blazewave.Conn` 适配成 `ConnInterface` |
| `config.go` | `Config` / `SessionConfig` / `RingConfig` 及默认值、校验 |
| `timing.go` / `timing_load.go` | 出站计时（只有 `load` tag 下才开启采样） |

## 时序

### 建连：`HandleRequestWithProperties`

```mermaid
sequenceDiagram
    autonumber
    participant H as HTTP handler
    participant P as BlazeWavePulse
    participant RP as RingPool
    participant S as blazewave.Server
    participant C as blazewave.Conn
    participant RL as 读循环
    participant SE as Session
    participant M as manager

    H->>P: HandleRequestWithProperties(w, r, tags, meta)
    P->>P: loopIdx = loopIndex++（轮询分片）
    P->>RP: Reader(i) / Writer(i) / Timer(i)（心跳开启时）
    P->>S: AcceptWithPools(w, r, pools，pools.Init = 绑定会话)
    S->>C: 握手、newConn
    C->>P: pools.Init(conn)（读循环启动前，同步执行）
    P->>SE: newSessionWithConfig：生成 key，从 ringSlotPool 借初始槽，bindConn 探测能力
    P->>C: Metadata.Set("sessionKey", key)
    P->>M: Put(key, session)
    M->>M: 持 manager.mu：bucket.Put，count++，indexTags，version++（O(1)，不重建快照）
    C-)RL: go startReadLoop()（从这里开始可能收到消息，会话已可查到）
    S-->>P: *Conn
    P->>P: 依次执行 OnConnect 回调
    alt 回调返回错误
        P->>M: Delete(key)
        P->>SE: Close()
    end
    P-->>H: nil
```

### 入站消息

```mermaid
sequenceDiagram
    autonumber
    participant RL as blazewave 读循环
    participant E as blazewave Event
    participant W as Pulse dispatchBinary
    participant M as manager
    participant App as 应用回调

    RL->>E: handleMessage(binary, payload)
    E->>W: 调用（构造时只注册一次；有中间件时先套中间件）
    alt 应用没注册 OnBinaryMessage
        W-->>E: nil，不查会话也不解码
    end
    W->>W: conn.Metadata.Get("sessionKey")
    alt 没有 key（只会出现在没走 HandleRequest 的连接上）
        W-->>E: nil，消息被丢弃
    end
    W->>M: Get(key)
    W->>W: messagePool 取 Proto，ReadBinary（Body 指向 payload，不拷贝）
    W->>App: 依次调用所有 OnBinaryMessage 回调（共用同一个 proto）
    W->>W: Reset 后放回 messagePool
```

回调里拿到的 `proto.Body` 指向 BlazeWave 的 `eventReadBuf`，回调返回后会被下一条消息覆盖。

### 广播入队

```mermaid
sequenceDiagram
    autonumber
    participant App as 调用方
    participant P as BlazeWavePulse
    participant BP as bufPool
    participant M as manager
    participant SE as Session × N
    participant R as Ring
    participant WP as writePool

    App->>P: Broadcast(ctx, proto)
    P->>BP: encodeBroadcastFrame → refBuf(refs=1)
    P->>M: sessions()（原子读取快照）
    alt N ≤ 64
        P->>SE: 当前 goroutine 串行入队
    else N > 64
        P->>SE: 切成 GOMAXPROCS 段，每段一个 goroutine，按段收集错误
    end
    loop 每个匹配的会话
        SE->>SE: retainRef；sendMu.Lock
        SE->>SE: writeStalled？是则 ErrWriteStalled 并 Close
        SE->>R: Push(outFrame)，满则翻倍；到上限返回 ErrRingFull
        SE->>SE: wake()：Idle→Queued 才提交
        SE->>WP: submit：非阻塞发进 queue，满则进 overflow 并通知 drainOverflow
    end
    P->>BP: releaseRef（调用方的引用）
    P-->>App: errors.Join(各会话错误)
```

`BroadcastOthers` 走同一路径，只是带一个过滤函数；`BroadcastToSessionTags` 从 tag 索引取会话；`BroadcastToSessionKeys` 逐个 `manager.Get`。

### 写出

```mermaid
sequenceDiagram
    autonumber
    participant WK as write worker
    participant SE as Session
    participant R as Ring
    participant ENG as outboundEngine
    participant AD as blazewaveConnAdapter
    participant C as blazewave.Conn

    WK->>WK: session := <-queue，记入 current[id]
    alt 会话已标记 slow 且这是主池
        WK->>ENG: 转交慢写池
    end
    WK->>SE: runQueuedWrites(&scratch)
    SE->>SE: CAS Queued→Running
    loop 直到环空、出错、变慢或关闭
        SE->>R: take(scratch ≤16 帧，≤64 KiB)
        SE->>ENG: beginWrite：writeStarted=now，inFlight 从 0 变 1 时启动巡检
        alt 多帧且支持批量写
            SE->>AD: WriteFrames(frames)
            AD->>C: WriteFrames：拷进一块缓冲，一次 Write
        else
            SE->>AD: WriteFrame(frame)（逐帧）
        end
        SE->>ENG: endWrite：writeStarted=0，inFlight--
        SE->>SE: 本次超过 1s 则 slow=true；写期限已设则清除
        SE->>SE: 每帧 releaseRef
        alt 写出错
            SE->>SE: writeErrors++，Close()
        end
    end
    SE->>SE: CAS Running→Idle；环里还有帧则 wake
```

### 慢写处理

```mermaid
sequenceDiagram
    autonumber
    participant WD as watchSlowWrites（5ms ticker）
    participant WP as writePool.current
    participant SE as Session
    participant C as blazewave.Conn
    participant B as 广播入队

    loop inFlight > 0 时
        WD->>WP: 扫描每个 worker 正在写的会话
        alt writeStarted 距今 > 1s
            WD->>SE: slow = true
            WD->>C: SetWriteDeadline(now + WriteStallLimit)
        end
    end
    Note over SE: 之后再次提交时转到 8 个慢写 worker，<br/>不再占用主池
    B->>SE: enqueueFrame
    alt 当前这次写已阻塞超过 WriteStallLimit（默认 30s）
        SE-->>B: ErrWriteStalled，Close 会话
    end
    C-->>SE: 写期限到，Write 返回错误 → writeErrors++，Close
```

### 关闭的四条路径

```mermaid
sequenceDiagram
    autonumber
    participant Peer as 对端
    participant RL as blazewave 读循环
    participant C as blazewave.Conn
    participant P as Pulse dispatch*
    participant M as manager
    participant SE as Session

    rect rgb(240,245,255)
    Note over Peer,SE: 1. 对端发 close 帧
    Peer->>RL: close 帧
    RL->>P: dispatchClose → 应用 OnClose 回调
    P->>M: Delete(key)
    P->>SE: release()：stopLoop（不关连接）
    RL->>C: close()
    C->>P: dispatchDisconnect：会话已删，直接返回
    end
    rect rgb(245,255,240)
    Note over Peer,SE: 2. 断线、读错误、心跳超时
    C->>C: close()
    C->>P: dispatchDisconnect → 应用 OnDisconnect 回调
    P->>M: Delete(key)
    P->>SE: release()
    end
    rect rgb(255,245,240)
    Note over Peer,SE: 3a. 应用 CloseSession / CloseAllSessions
    P->>M: Delete(key)
    P->>SE: Close()：stopLoop + conn.CloseNow
    C->>P: dispatchDisconnect：会话已删，直接返回（应用的 OnDisconnect 不会触发）
    end
    rect rgb(255,250,235)
    Note over Peer,SE: 3b. 写出错、写停滞
    SE->>SE: Close()：stopLoop + conn.CloseNow（不先删会话）
    C->>P: dispatchDisconnect → 应用 OnDisconnect 回调
    P->>M: Delete(key)
    end
    rect rgb(250,250,250)
    Note over Peer,SE: 4. Stop()
    P->>SE: 对每个会话 Delete + Close
    P->>SE: waitExit（等写状态机收尾）
    P->>P: engine.stop，关闭自有 RingPool 的定时器
    end
```

`release()` 只停写不关连接，因为它是在 BlazeWave 的 `close()` 回调里调用的，再调 `Conn.Close` 会在 `closeOnce` 上死锁。

应用能收到哪个回调取决于关闭来源：对端发 close 帧时只有 `OnClose`；断线、心跳超时、写出错时只有 `OnDisconnect`；应用自己调用 `CloseSession` / `CloseAllSessions` / `Stop` 时两者都不触发；应用直接调用 `Session.Close()` 走的是 3b 路径，会触发 `OnDisconnect`。

## 用到的 BlazeWave 接口

| Pulse 用到的 BlazeWave 接口 | 用途 |
| --- | --- |
| `NewServer`、`WithServerHeartbeatInterval/Timeout` | 构造服务端 |
| `Server.AcceptWithPools`、`DynamicPools` | 按连接指定读写缓冲和定时器分片 |
| `Server.OnBinaryMessage/OnClose/OnDisconnect/OnError/OnPing/OnPong` | 挂回调；Pulse 不用 BlazeWave 的 `OnConnect`，自己的 `OnConnect` 在会话登记之后执行 |
| `Conn.Metadata` | 存 `sessionKey`，从 `Conn` 反查会话 |
| `Conn.WriteFrame`、`Conn.WriteFrames` | 写出已编码的共享帧 |
| `Conn.WriteParts` | `ConnInterface.WriteMessage`（出站主路径不用） |
| `Conn.SetWriteDeadline` | 慢写时解开阻塞 |
| `Conn.CloseNow` | 会话关闭 |
