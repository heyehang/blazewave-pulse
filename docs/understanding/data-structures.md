# Data structures

English | [中文](../zh/understanding/data-structures.md)

This page describes how Pulse's core structures relate to each other, the lifecycle of a broadcast frame, the session write state machine, and the locks. For the sequences in which each structure is used, see [Architecture and sequences](architecture.md).

## Overview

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
    manager *-- bucket : 32, located by key hash
    bucket o-- Session : main table
    manager o-- Session : snapshot and tag index hold the same pointers
    Session *-- Ring
    Session --> blazewaveConnAdapter : conn
    Session --> outboundEngine : submit
    Session --> runtimeStats
    Ring *-- outFrame
    Ring --> ringSlotPool : borrow/return slot arrays
    outFrame --> refBuf : one reference per session
    refBuf ..> bufPool : recycled when refs reach zero
    outboundEngine *-- writePool : main / slow
    writePool o-- Session : queue holds sessions waiting to write
    writePool ..> writeScratch : one per worker
```

Key relationships:

- **Sessions are indexed in three places.** `bucket.sessions` is the main table, used for lookup by key. `manager.snapshot` is a slice of all sessions, used by `Broadcast` and `Range`. `manager.tags` is the reverse index from tag to session set, used by `BroadcastToSessionTags`. `Put` / `Delete` update the main table and the tag index and increment `manager.version`. The snapshot is rebuilt on demand: when `Broadcast` / `Range` finds that the snapshot version is behind, it rebuilds the snapshot once under `manager.mu`. Connecting and disconnecting are therefore O(1). The O(N) rebuild happens only when something changed between two broadcasts, and at most once per broadcast (about 4.6 ms for 500k sessions, negligible compared with a single 500k fan-out).
- **A broadcast is encoded only once.** See the next section.
- **Writes do not occupy a per-session goroutine.** A session enters `writePool.queue` only when its `Ring` is non-empty, and a shared worker writes it out.
- **`Session.conn` is an interface.** In production it is `blazewaveConnAdapter`. `bindConn` probes whether it implements `WriteFrames` (batched writes) and `SetWriteDeadline` (slow-write handling).

## A broadcast is encoded only once

`encodeBroadcastFrame` writes the WebSocket frame header, the 16-byte application header, and the body into one `refBuf`. Each target session's `Ring` holds an `outFrame` that points to the same `refBuf`, and the reference count decides when it is recycled. A broadcast to N sessions therefore has one encoding and one copy in memory; each session adds only one atomic increment and one ring slot.

A `refBuf` contains a server frame that can be written directly to the socket:

```text
+--------------------+-----------+------------+---------+--------+--------+---------+
| WS header 2/4/10 B | packLen 4 | headerLen 2| ver 2   | op 4   | seq 4  | body    |
| 0x82 + length      | 16+len    | always 16  | low 16  |        |        |         |
+--------------------+-----------+------------+---------+--------+--------+---------+
                     |<---- 16-byte application header (big-endian) ----->|
```

In the inbound direction, `Proto.ReadBinary` parses the same 16-byte header, with a body limit of `MaxBodySize` (4 KiB). Outbound encoding does not check this limit.

## `refBuf` reference counting

| When | Operation | Change in refs |
| --- | --- | --- |
| `encodeBroadcastFrame` | `bufPool.acquire` takes a free buffer from one of 12 size classes from 64 B to 128 KiB; above 128 KiB the buffer is allocated directly and not recycled | Set to 1 (held by the broadcast caller) |
| `enqueueSharedFrame` for each session | `retainRef`; once `Ring.Push` succeeds, the reference is handed to the ring | +1; −1 immediately if the enqueue fails |
| A worker finishes writing a batch | `releaseRef` for each frame in the batch | −1 per frame |
| Session close, `Ring.Release` / `dropQueuedLocked` | `releaseRef` for frames still in the queue | −1 per frame |
| The broadcast caller has gone through all sessions | `releaseRef` | −1 |
| Reaches zero | Returned to `bufPool.free[class]` | — |

For single sends with `SendBinary` / `SendToSessionKey`, the caller's reference is handed directly to the ring with no extra retain.

## Session write state machine

```mermaid
stateDiagram-v2
    [*] --> Idle: newSession
    Idle --> Queued: wake() CAS, engine.submit
    Queued --> Running: worker runQueuedWrites CAS
    Running --> Idle: CAS after one round; wake again if the ring has frames
    Running --> Running: drainWrites loop takes ≤16 frames / ≤64 KiB
    Idle --> Closed: stopLoop Swap, finishExit directly
    Queued --> Closed: stopLoop Swap, submit once more so a worker finishes up
    Running --> Closed: sees done or CAS fails, finishExit
    Closed --> [*]: finishExit - Ring.Release, close(exited)
```

`wake()` submits only from `Idle`, so a session appears in the queue at most once, and at most one worker writes it at a time.

## Locks and atomics

| Name | What it protects |
| --- | --- |
| `manager.mu` | Serializes `Put` / `Delete` / `Clear` so that the buckets, the count, the tag index, and the snapshot change together. Acquired before `bucket.mu` and `tagMu` |
| `bucket.mu` | The bucket map |
| `manager.tagMu` | The reverse tag index |
| `manager.snapshot` (atomic pointer) + `manager.version` | The slice of all sessions. Readers take no lock when the version matches; when it is behind, a reader rebuilds it under `manager.mu` |
| `Session.sendMu` | Enqueueing: serializes the stall check, `Ring.Push`, and `wake` |
| `Ring.mu` | Read/write indexes, growing and shrinking. `take` copies a batch out under the lock and writes outside it |
| `Session.writeState` (atomic) | The write state machine |
| `writePool.overflowMu` | The overflow list used when the submit queue is full |
| `bufPool.mu` / `ringSlotPool.mu` | Process-wide free lists |
| `BlazeWavePulse.handlerMu` | Serializes registration only. Dispatch reads the atomic snapshot `handlers` without locking or copying |

## What each connection uses

The figures come from measurements with 200k connections (Go 1.27, 64-bit). See [Performance characteristics](performance.md#per-connection-memory).

| Resource | Size | When it is held | Tunable |
| --- | --- | --- | --- |
| Read goroutine stack | About 4 KiB | For the lifetime of the connection | Can only be removed in phase two (event-driven reads) |
| `bufio.Reader` read buffer | 4 KiB by default | Always | `ReadBufferSize` |
| Handshake `*http.Request` and its headers | About 1.6 KiB | Kept for the lifetime of the session by default | Released with `DiscardRequest = true` |
| `Session`, BlazeWave `Conn`, `Ring` (8 initial slots), bucket map entry | About 5 KiB (the rest of the heap) | Always | — |
| BlazeWave message buffer `eventReadBuf` | Size of the largest message received | Grows on demand and does not shrink | Limit inbound message size |
| Write buffer `bw` | 8 KiB | Borrowed from `RingPool` only during the general write path (control frames, compression) and returned after the write; the direct write path used by broadcasts does not use it | — |
| Outbound frames | Shared, not counted per connection | While queued in the ring | — |
| Write goroutine | 0 | Writes are done by shared workers | `WriteWorkers` and other constants |

Total: about 14.9 KiB with the default config (heap about 10.9 KiB + stack about 4 KiB), and about 11.3 KiB with the low-memory config (`ReadBufferSize = 2048` plus `DiscardRequest`). The kernel needs another 3–5 KiB or so per TCP connection.
