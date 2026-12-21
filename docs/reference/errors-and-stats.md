# Errors and stats

English | [中文](../zh/reference/errors-and-stats.md)

## Errors on the send path

Broadcast methods combine the per-session errors with `errors.Join`. Check them with `errors.Is`.

| Error | Source | Meaning | Session still present? |
| --- | --- | --- | --- |
| `ErrRingFull` | Enqueue | The session's outbound queue has grown to `MaxRingSize` and is still full; this message is dropped | Yes |
| `ErrWriteStalled` | Enqueue | The session's current write has been blocked for longer than `WriteStallLimit` | Closed |

Errors from the write itself (peer disconnected, write timeout) are not returned to the sender. When a write worker hits an error, it closes the session, counts it in `Stats().WriteErrors`, and fires `OnDisconnect`.

## Protocol and other errors

| Error | Meaning |
| --- | --- |
| `ErrProtoPackLen` | The inbound message is shorter than 16 bytes, or `packLen` is out of range |
| `ErrProtoHeaderLen` | The inbound message's `headerLen` is not 16 |
| `ErrMessageNil` | `Proto.WriteConn`, a broadcast method, or a targeted send method received a nil `proto` |
| `ErrConnNil` | The session has no connection bound to it |
| `ErrRingEmpty`, `ErrRingNil` | Internal use |
| `ErrInvalidBucketCount` | Reserved and currently never returned: a bucket count that is not a power of 2 is rounded automatically |

## Stats

`pulse.Stats()` returns a snapshot. The counters increase monotonically from the time the instance is created.

| Field | Meaning | What steady growth indicates |
| --- | --- | --- |
| `Sessions` | Current number of sessions | — |
| `RingFull` | Number of messages dropped because of `ErrRingFull` | Some client reads more slowly than you send |
| `RingGrow` | Number of times an outbound queue grew | A backlog has occurred; occasional growth is normal |
| `WriteErrors` | Number of sessions closed because of write errors | Clients disconnecting abnormally, or network problems |
| `WriteStalled` | Number of messages rejected because of `ErrWriteStalled` | Some client has not read anything for a long time |

Feed the per-second deltas of these four counters into your monitoring.
