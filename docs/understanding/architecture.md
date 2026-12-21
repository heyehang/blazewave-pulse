# Architecture and sequences

English | [中文](../zh/understanding/architecture.md)

This page describes the parts that make up Pulse and the steps a connection goes through from establishment to close. For the fields and locks of each structure, see [Data structures](data-structures.md). For the read and write paths of the underlying BlazeWave, see [BlazeWave architecture](https://github.com/heyehang/blazewave/blob/main/docs/understanding/architecture.md).

## Layers

```mermaid
flowchart TB
    App["Application: HTTP handler, OnBinaryMessage and other callbacks, Broadcast*"]
    subgraph Pulse["blazewave-pulse"]
        BWP["BlazeWavePulse<br/>entry point, callback registration, Stats"]
        MGR["manager / bucket<br/>session table, snapshot, tag index"]
        SES["Session<br/>state machine, slow-write detection"]
        RING["Ring<br/>per-session outbound queue"]
        ENG["outboundEngine / writePool<br/>shared write workers, slow-write workers, watchdog"]
        BUF["bufPool / ringSlotPool<br/>reference-counted frame buffers, slot-array free lists"]
        AD["blazewaveConnAdapter"]
    end
    subgraph BW["blazewave"]
        SRV["Server + Event"]
        CONN["Conn<br/>read loop, WriteFrame(s), heartbeat"]
        POOL["core/pool.RingPool<br/>read/write buffers, timer shards"]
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

| File | Responsibility |
| --- | --- |
| `blaze_wave_pulse.go` | `BlazeWavePulse`: construction, `HandleRequestWithProperties`, the `Broadcast*` methods, the session management API, `Stats`, `Stop` |
| `event.go` | Attaches Pulse callbacks to the `Event` of `blazewave.Server`; `dispatchClose` / `dispatchDisconnect` remove the session |
| `manager.go` / `bucket.go` | 32 (configurable) FNV-1a buckets; the full session snapshot `snapshot`; the reverse tag index |
| `session.go` | `Session`: enqueueing, the write state machine, batched writes, slow-write detection, close |
| `ring.go` | `Ring`: a locked ring queue that doubles up to a limit when full and shrinks back to its initial size when empty |
| `wire.go` / `protocol.go` / `const.go` | Frame encoding (WebSocket header + 16-byte application header + body), `Proto` parsing |
| `bufpool.go` | The reference-counted `refBuf` buffer and its size-class free lists; `ringSlotPool`; `sessionSlicePool` |
| `write_pool.go` | `outboundEngine`, `writePool`, the slow-write watchdog |
| `conn.go` | `blazewaveConnAdapter`: adapts `*blazewave.Conn` to `ConnInterface` |
| `config.go` | `Config` / `SessionConfig` / `RingConfig`, their defaults and validation |
| `timing.go` / `timing_load.go` | Outbound timing (sampling is enabled only under the `load` tag) |

## Sequences

### Connecting: `HandleRequestWithProperties`

```mermaid
sequenceDiagram
    autonumber
    participant H as HTTP handler
    participant P as BlazeWavePulse
    participant RP as RingPool
    participant S as blazewave.Server
    participant C as blazewave.Conn
    participant RL as Read loop
    participant SE as Session
    participant M as manager

    H->>P: HandleRequestWithProperties(w, r, tags, meta)
    P->>P: loopIdx = loopIndex++ (round-robin shard)
    P->>RP: Reader(i) / Writer(i) / Timer(i) (when heartbeat is enabled)
    P->>S: AcceptWithPools(w, r, pools, pools.Init = bind session)
    S->>C: Handshake, newConn
    C->>P: pools.Init(conn) (synchronous, before the read loop starts)
    P->>SE: newSessionWithConfig: generate key, borrow initial slots from ringSlotPool, bindConn probes capabilities
    P->>C: Metadata.Set("sessionKey", key)
    P->>M: Put(key, session)
    M->>M: Holding manager.mu: bucket.Put, count++, indexTags, version++ (O(1), snapshot not rebuilt)
    C-)RL: go startReadLoop() (messages may arrive from here on; the session is already findable)
    S-->>P: *Conn
    P->>P: Run OnConnect callbacks in order
    alt A callback returns an error
        P->>M: Delete(key)
        P->>SE: Close()
    end
    P-->>H: nil
```

### Inbound messages

```mermaid
sequenceDiagram
    autonumber
    participant RL as blazewave read loop
    participant E as blazewave Event
    participant W as Pulse dispatchBinary
    participant M as manager
    participant App as Application callbacks

    RL->>E: handleMessage(binary, payload)
    E->>W: Call (registered once at construction; wrapped by middleware first if any)
    alt Application registered no OnBinaryMessage
        W-->>E: nil, no session lookup or decoding
    end
    W->>W: conn.Metadata.Get("sessionKey")
    alt No key (only on connections that did not go through HandleRequest)
        W-->>E: nil, message dropped
    end
    W->>M: Get(key)
    W->>W: Take Proto from messagePool, ReadBinary (Body points into payload, not copied)
    W->>App: Call all OnBinaryMessage callbacks in order (sharing one proto)
    W->>W: Reset and return to messagePool
```

The `proto.Body` that a callback receives points into BlazeWave's `eventReadBuf`. After the callback returns, the next message overwrites it.

### Broadcast enqueue

```mermaid
sequenceDiagram
    autonumber
    participant App as Caller
    participant P as BlazeWavePulse
    participant BP as bufPool
    participant M as manager
    participant SE as Session × N
    participant R as Ring
    participant WP as writePool

    App->>P: Broadcast(ctx, proto)
    P->>BP: encodeBroadcastFrame → refBuf(refs=1)
    P->>M: sessions() (atomic snapshot load)
    alt N ≤ 64
        P->>SE: Enqueue serially in the current goroutine
    else N > 64
        P->>SE: Split into GOMAXPROCS segments, one goroutine each, collect errors per segment
    end
    loop Each matching session
        SE->>SE: retainRef; sendMu.Lock
        SE->>SE: writeStalled? If so, ErrWriteStalled and Close
        SE->>R: Push(outFrame); double when full; ErrRingFull at the limit
        SE->>SE: wake(): submit only on Idle→Queued
        SE->>WP: submit: non-blocking send to queue; if full, go to overflow and notify drainOverflow
    end
    P->>BP: releaseRef (the caller's reference)
    P-->>App: errors.Join(per-session errors)
```

`BroadcastOthers` takes the same path with a filter function. `BroadcastToSessionTags` takes sessions from the tag index. `BroadcastToSessionKeys` calls `manager.Get` for each key.

### Writing

```mermaid
sequenceDiagram
    autonumber
    participant WK as write worker
    participant SE as Session
    participant R as Ring
    participant ENG as outboundEngine
    participant AD as blazewaveConnAdapter
    participant C as blazewave.Conn

    WK->>WK: session := <-queue, record in current[id]
    alt Session is marked slow and this is the main pool
        WK->>ENG: Hand off to the slow-write pool
    end
    WK->>SE: runQueuedWrites(&scratch)
    SE->>SE: CAS Queued→Running
    loop Until the ring is empty, an error occurs, the session turns slow, or it closes
        SE->>R: take(scratch ≤16 frames, ≤64 KiB)
        SE->>ENG: beginWrite: writeStarted=now; start the watchdog when inFlight goes from 0 to 1
        alt Multiple frames and batched write supported
            SE->>AD: WriteFrames(frames)
            AD->>C: WriteFrames: copy into one buffer, one Write
        else
            SE->>AD: WriteFrame(frame) (frame by frame)
        end
        SE->>ENG: endWrite: writeStarted=0, inFlight--
        SE->>SE: If this write took over 1s, slow=true; clear the write deadline if set
        SE->>SE: releaseRef for each frame
        alt Write error
            SE->>SE: writeErrors++, Close()
        end
    end
    SE->>SE: CAS Running→Idle; wake if the ring still has frames
```

### Slow-write handling

```mermaid
sequenceDiagram
    autonumber
    participant WD as watchSlowWrites (5ms ticker)
    participant WP as writePool.current
    participant SE as Session
    participant C as blazewave.Conn
    participant B as Broadcast enqueue

    loop While inFlight > 0
        WD->>WP: Scan the session each worker is writing
        alt writeStarted more than 1s ago
            WD->>SE: slow = true
            WD->>C: SetWriteDeadline(now + WriteStallLimit)
        end
    end
    Note over SE: Later submissions go to the 8 slow-write workers<br/>and no longer occupy the main pool
    B->>SE: enqueueFrame
    alt The current write has blocked longer than WriteStallLimit (default 30s)
        SE-->>B: ErrWriteStalled, Close the session
    end
    C-->>SE: Write deadline reached, Write returns an error → writeErrors++, Close
```

### The four close paths

```mermaid
sequenceDiagram
    autonumber
    participant Peer as Peer
    participant RL as blazewave read loop
    participant C as blazewave.Conn
    participant P as Pulse dispatch*
    participant M as manager
    participant SE as Session

    rect rgb(240,245,255)
    Note over Peer,SE: 1. Peer sends a close frame
    Peer->>RL: close frame
    RL->>P: dispatchClose → application OnClose callbacks
    P->>M: Delete(key)
    P->>SE: release(): stopLoop (connection not closed)
    RL->>C: close()
    C->>P: dispatchDisconnect: session already deleted, return
    end
    rect rgb(245,255,240)
    Note over Peer,SE: 2. Disconnect, read error, heartbeat timeout
    C->>C: close()
    C->>P: dispatchDisconnect → application OnDisconnect callbacks
    P->>M: Delete(key)
    P->>SE: release()
    end
    rect rgb(255,245,240)
    Note over Peer,SE: 3a. Application calls CloseSession / CloseAllSessions
    P->>M: Delete(key)
    P->>SE: Close(): stopLoop + conn.CloseNow
    C->>P: dispatchDisconnect: session already deleted, return (application OnDisconnect does not fire)
    end
    rect rgb(255,250,235)
    Note over Peer,SE: 3b. Write error, write stall
    SE->>SE: Close(): stopLoop + conn.CloseNow (session not deleted first)
    C->>P: dispatchDisconnect → application OnDisconnect callbacks
    P->>M: Delete(key)
    end
    rect rgb(250,250,250)
    Note over Peer,SE: 4. Stop()
    P->>SE: Delete + Close for each session
    P->>SE: waitExit (wait for the write state machine to finish)
    P->>P: engine.stop, close the timers of the owned RingPool
    end
```

`release()` only stops writing and does not close the connection, because it is called from BlazeWave's `close()` callback. Calling `Conn.Close` there would deadlock on `closeOnce`.

Which callback the application receives depends on the close source. When the peer sends a close frame, only `OnClose` fires. On a disconnect, heartbeat timeout, or write error, only `OnDisconnect` fires. When the application itself calls `CloseSession` / `CloseAllSessions` / `Stop`, neither fires. When the application calls `Session.Close()` directly, the close takes path 3b and `OnDisconnect` fires.

## BlazeWave APIs used

| BlazeWave API used by Pulse | Purpose |
| --- | --- |
| `NewServer`, `WithServerHeartbeatInterval/Timeout` | Construct the server |
| `Server.AcceptWithPools`, `DynamicPools` | Assign read/write buffers and timer shards per connection |
| `Server.OnBinaryMessage/OnClose/OnDisconnect/OnError/OnPing/OnPong` | Attach callbacks. Pulse does not use BlazeWave's `OnConnect`; its own `OnConnect` runs after the session is registered |
| `Conn.Metadata` | Stores `sessionKey`, used to look up the session from a `Conn` |
| `Conn.WriteFrame`, `Conn.WriteFrames` | Write encoded shared frames |
| `Conn.WriteParts` | `ConnInterface.WriteMessage` (not used on the main outbound path) |
| `Conn.SetWriteDeadline` | Unblocks a slow write |
| `Conn.CloseNow` | Session close |
