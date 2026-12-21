# Broadcast and targeted send

English | [中文](../zh/how-to/broadcast.md)

This page shows how to send a message to all, some, or a single session, and how to handle send failures. For why a broadcast is encoded only once, see [Data structures](../understanding/data-structures.md#a-broadcast-is-encoded-only-once).

## Send to all sessions

```go
p := &blazewavepulse.Proto{Version: 1, Operation: 1, Sequence: 1, Body: body}
err := pulse.Broadcast(ctx, p)
```

After `Broadcast` returns, you can immediately reuse or modify `body`: the payload has already been copied into a shared frame.

## Send to all sessions except one

This is commonly used to "forward to everyone else, not back to the sender":

```go
pulse.OnBinaryMessage(func(ctx context.Context, s *blazewavepulse.Session, p *blazewavepulse.Proto) error {
	return pulse.BroadcastOthers(ctx, p, s.Key())
})
```

## Send by tag

Tag sessions when they connect, then broadcast by tag:

```go
http.HandleFunc("/ws", func(w http.ResponseWriter, r *http.Request) {
	tags := map[string]struct{}{"room:42": {}}
	meta := map[string]any{"uid": r.URL.Query().Get("uid")}
	_ = pulse.HandleRequestWithProperties(w, r, tags, meta)
})

pulse.BroadcastToSessionTags(ctx, p, "room:42")
```

When you pass multiple tags, every session that has any one of them receives the message, and each session receives it only once. Tags use a reverse index, so the cost depends only on the number of matching sessions, not on the total number of sessions.

## Send by session key

```go
pulse.SendToSessionKey(ctx, key, p)                      // one session
pulse.BroadcastToSessionKeys(ctx, p, []string{k1, k2})   // a group of sessions
```

Sessions whose key does not exist are skipped; in that case `SendToSessionKey` returns nil and reports no error. `BroadcastToSessionKeys` also accepts trailing tags, in which case it sends only to the sessions in the key group that have any one of those tags.

Pulse generates the session key when the connection is established; get it with `Session.Key()`. To send by your own user ID, maintain a "user ID → session key" map in `OnConnect`, or use the user ID as a tag.

## Reply to the sender in a callback

```go
pulse.OnBinaryMessage(func(ctx context.Context, s *blazewavepulse.Session, p *blazewavepulse.Proto) error {
	return s.SendBinary(ctx, 1, 2, p.Sequence, []byte("ack"))
})
```

`SendBinary` copies the body, so you can reuse it after the call returns.

## Handle send failures

Broadcast methods merge the errors from individual sessions with `errors.Join` and return the result. A failure on one session does not affect other sessions.

| Error | Meaning | What you should do |
| --- | --- | --- |
| `ErrRingFull` | This session's outbound queue has already grown to `MaxRingSize` and is still full; the message is dropped | The peer reads too slowly. You can ignore it (the session is still alive), or call `CloseSession` explicitly; if it keeps happening, increase `MaxRingSize` or reduce the send rate |
| `ErrWriteStalled` | The current write has been blocked longer than `WriteStallLimit`, and the session has been closed | Nothing to do; the peer sees a disconnect |

When `proto` is nil, broadcast and targeted send methods return `ErrMessageNil` directly.

To check whether a particular error is included:

```go
if err := pulse.Broadcast(ctx, p); errors.Is(err, blazewavepulse.ErrRingFull) {
	metrics.Inc("ring_full")
}
```

For global counters, see `pulse.Stats()`; for what each field means, see [Errors and stats](../reference/errors-and-stats.md).

## Notes on large-scale broadcast

The time a full broadcast takes is proportional to the number of connections. With 200k connections, one broadcast performs 200k writes, which takes about 0.5 s to finish on 4 cores. When you need lower latency, send by tag per room or group instead of sending to everyone every time. For details, see [Performance characteristics](../understanding/performance.md#full-broadcast-latency-is-set-by-the-total-fan-out).
