# Wire protocol

English | [中文](../zh/reference/protocol.md)

Each Pulse message is one WebSocket **binary** message. Its payload consists of a 16-byte header followed by the body. Text messages are not supported.

## Message format

All integers are big-endian.

| Offset | Length | Field | Description |
| --- | --- | --- | --- |
| 0 | 4 | `packLen` | Total length of header plus body, that is, `16 + len(body)` |
| 4 | 2 | `headerLen` | Always 16; any other value is rejected |
| 6 | 2 | `ver` | Version; the low 16 bits of `Proto.Version` |
| 8 | 4 | `op` | Operation code; maps to `Proto.Operation`, meaning defined by the application |
| 12 | 4 | `seq` | Sequence number; maps to `Proto.Sequence`, meaning defined by the application |
| 16 | `packLen - 16` | `body` | Application data |

```text
0               4       6       8               12              16
+---------------+-------+-------+---------------+---------------+------------
|    packLen    | hLen  |  ver  |      op       |      seq      |  body ...
+---------------+-------+-------+---------------+---------------+------------
```

## Full frame written by the server

A frame sent by the server is a WebSocket frame header followed by the payload above:

```text
+--------------------+---------------------------+---------+
| WS header 2/4/10 B | 16-byte header            | body    |
| 0x82 + length      |                           |         |
+--------------------+---------------------------+---------+
```

`0x82` means FIN=1, opcode=2 (binary). Server frames are not masked. For a broadcast, this whole block is encoded only once and shared by all target sessions.

## Validation rules

When the server receives a message:

| Condition | Result |
| --- | --- |
| Payload shorter than 16 bytes | `ErrProtoPackLen`; the message is dropped |
| `packLen` less than 0 or greater than `16 + MaxBodySize` (4112) | `ErrProtoPackLen` |
| `headerLen` not equal to 16 | `ErrProtoHeaderLen` |
| `packLen` less than 16, or greater than the number of bytes actually received | `ErrProtoPackLen` |
| `packLen` equal to 16 | `Body` is nil |
| More bytes received than `packLen` | The extra bytes are ignored |

When parsing fails, the error is first passed to the `OnError` callback, and then the connection is closed.

## Limits

| Direction | Body limit |
| --- | --- |
| Inbound | `MaxBodySize` = 4096 B |
| Outbound | Not checked. If the peer also parses with the Pulse protocol, it rejects messages larger than 4096 B |

## Encoding and decoding in Go

```go
var p blazewavepulse.Proto
if err := p.ReadBinary(payload); err != nil { ... } // p.Body points into payload; not copied

p.Init(1, 2, 3, body) // copies body; body can be reused after the call returns
```
