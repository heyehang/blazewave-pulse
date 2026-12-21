# BlazeWave Pulse

[![Go Version](https://img.shields.io/badge/Go-1.27+-00ADD8?style=flat&logo=go&logoColor=white)](https://golang.org)
[![License](https://img.shields.io/badge/License-Apache%202.0-blue.svg)](LICENSE.txt)
[![Built on BlazeWave](https://img.shields.io/badge/Built%20on-BlazeWave-orange.svg)](https://github.com/heyehang/blazewave)

English | [中文](README_zh.md)

BlazeWave Pulse is a WebSocket server framework for Go that broadcasts one encoded frame to many sessions.

## Install

```sh
go get github.com/heyehang/blazewave-pulse/v2
```

## Highlights

- Broadcast encodes once: every target session shares one reference-counted frame
- No write goroutine per connection: shared write workers coalesce up to 16 frames / 64 KiB into one `WriteFrames` call
- Slow clients are isolated in a separate worker pool and closed after a [write stall](docs/reference/errors-and-stats.md)
- [Send](docs/how-to/broadcast.md) to everyone, everyone else, a list of session keys or session tags
- O(1) session add and remove; the full snapshot is rebuilt lazily at broadcast time, and tags use a reverse index
- Sessions are registered before the read loop starts, so the first message always finds its session
- [16-byte binary protocol](docs/reference/protocol.md) with bounds-checked parsing
- About 15 KiB per connection by default, about 11 KiB [tuned for scale](docs/how-to/tune-for-scale.md)
- [Stats](docs/reference/errors-and-stats.md) for session count, queue growth and overflow, write errors and write stalls
- [Deployment guide](docs/how-to/deploy-linux.md) for Ubuntu 24.04
- No third-party runtime dependencies besides BlazeWave

Architecture, sequences and per-connection memory are covered in [architecture](docs/understanding/architecture.md) and [data structures](docs/understanding/data-structures.md).

## Roadmap

- [ ] Load tests over TCP on Linux hardware, and side-by-side comparisons with other frameworks ([plan](bench/results/2026-12-20-linux-plan.md))
- [ ] Enforce `MaxBodySize` on outbound bodies
- [ ] Lower per-message CPU at low message rates ([details](docs/understanding/performance.md))

## Examples

Run the examples from the `examples` directory. Both use the 16-byte binary protocol with a JSON body.

| [Chat](examples/chat/) | [Shared mascot](examples/shared-mascot/) |
| --- | --- |
| ![Chat demo](examples/chat/static/chat_example.gif) | ![Shared mascot demo](examples/shared-mascot/static/mascot.gif) |
| `cd examples && go run ./chat`, then open <http://localhost:8880> | `cd examples && go run ./shared-mascot`, then open <http://localhost:8881> |
| Group chat with generated usernames, join and leave notices and auto-reconnect | Many users steer one Go mascot by mouse or drag; positions sync live |

### Server

```go
pulse := blazewavepulse.New()

pulse.OnConnect(func(ctx context.Context, s *blazewavepulse.Session) error {
	log.Printf("connected: %s", s.Key())
	return nil
})

pulse.OnBinaryMessage(func(ctx context.Context, s *blazewavepulse.Session, p *blazewavepulse.Proto) error {
	// p.Body is reused by the next message; Broadcast copies it.
	return pulse.Broadcast(ctx, p)
})

http.HandleFunc("/ws", func(w http.ResponseWriter, r *http.Request) {
	// HandleRequest returns once the handshake is done; the session stays open.
	if err := pulse.HandleRequest(w, r); err != nil {
		log.Printf("upgrade: %v", err)
	}
})
log.Fatal(http.ListenAndServe(":8080", nil))
```

### Client (browser)

```js
const ws = new WebSocket("ws://localhost:8080/ws");
ws.binaryType = "arraybuffer";

function encode(op, seq, text) {
  const body = new TextEncoder().encode(text);
  const buf = new ArrayBuffer(16 + body.length);
  const v = new DataView(buf);
  v.setUint32(0, 16 + body.length); // packLen
  v.setUint16(4, 16);               // headerLen
  v.setUint16(6, 1);                // ver
  v.setUint32(8, op);               // op
  v.setUint32(12, seq);             // seq
  new Uint8Array(buf, 16).set(body);
  return buf;
}

ws.onmessage = (e) => console.log("recv:", new TextDecoder().decode(new Uint8Array(e.data, 16)));
ws.onopen = () => ws.send(encode(1, 1, "hello"));
```

The full walkthrough is in the [quick start](docs/start/quickstart.md).

## Comparison

### BlazeWave

Use [BlazeWave](https://github.com/heyehang/blazewave) directly when you need text messages, your own wire format, a Go client, or per-connection logic without sessions. Pulse adds the session table, the binary protocol and the shared-frame broadcast engine on top of it.

### Hub with a writer goroutine per client

The common hub pattern, as in the [gorilla/websocket chat example](https://github.com/gorilla/websocket/tree/main/examples/chat), gives each client a send channel and a writer goroutine, and each writer frames the message for its own connection. Pulse encodes a broadcast once, shares the frame across sessions, and writes from a fixed pool of workers. The two have not been benchmarked side by side.

## Performance at a glance

Apple M1 Max, 4 server cores, Unix socket, 64 B broadcast to all sessions:

| Metric | Value |
| --- | --- |
| Throughput knee | ~610k deliveries/s at 1k–4k connections; 500–600k/s at 100k; ~400k/s at 200k |
| Arrival p99 | 3.0 ms at 1024 connections × 400/s |
| Memory per connection | 14.9 KiB default, 11.3 KiB low-memory config |
| Soak | 10k connections for 30 min and 200k for 10 min: no loss, no leaks |

Not yet measured over TCP on Linux hardware. See [benchmarks](bench/README.md) and [performance](docs/understanding/performance.md).

## Documentation

| | |
| --- | --- |
| [Quick start](docs/start/quickstart.md) | First steps |
| [How-to guides](docs/README.md) | Broadcast and targeted sends, tuning memory for scale, deploying on Ubuntu 24.04, running load tests |
| [Reference](docs/reference/api.md) | API, config, wire protocol, errors and stats, load-test variables |
| [Understanding](docs/understanding/architecture.md) | Architecture and sequences, data structures, performance, design decisions |
| [Benchmarks](bench/README.md) | Method, knee rules, results |
| [Changes](CHANGES.md) | Changes, fixes, known issues |

## License

[Apache 2.0](LICENSE.txt)
