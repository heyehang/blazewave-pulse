# Quick start

English | [中文](../zh/start/quickstart.md)

This page walks you through building a minimal broadcast service: after browsers connect, any message sent by one client is forwarded to all online clients. It takes about 10 minutes.

## Prerequisites

- Go 1.27 or later.

Create a module and add the dependency:

```sh
mkdir pulse-demo && cd pulse-demo
go mod init pulse-demo
go get github.com/heyehang/blazewave-pulse/v2
```

## Step 1: Write the server

Create `main.go`:

```go
package main

import (
	"context"
	"log"
	"net/http"

	"github.com/heyehang/blazewave/v2"
	blazewavepulse "github.com/heyehang/blazewave-pulse/v2"
)

func main() {
	pulse := blazewavepulse.New()

	pulse.OnConnect(func(ctx context.Context, s *blazewavepulse.Session) error {
		log.Printf("connected: %s", s.Key())
		return nil
	})

	pulse.OnBinaryMessage(func(ctx context.Context, s *blazewavepulse.Session, p *blazewavepulse.Proto) error {
		// p.Body is overwritten by the next message after the callback returns; Broadcast copies it first.
		return pulse.Broadcast(ctx, p)
	})

	pulse.OnClose(func(ctx context.Context, s *blazewavepulse.Session, code blazewave.StatusCode, reason string) error {
		log.Printf("closed: %s %d", s.Key(), code)
		return nil
	})

	http.HandleFunc("/ws", func(w http.ResponseWriter, r *http.Request) {
		if err := pulse.HandleRequest(w, r); err != nil {
			log.Printf("upgrade: %v", err)
		}
	})

	log.Println("listening on :8080")
	log.Fatal(http.ListenAndServe(":8080", nil))
}
```

`HandleRequest` returns immediately after the handshake completes. The connection is owned by BlazeWave's event read loop and stays alive after the handler returns. Do not close it in the handler.

## Step 2: Run it

```sh
go run .
```

When you see `listening on :8080`, the service is up.

## Step 3: Send a message from the browser

Pulse only sends and receives binary messages, and each message starts with a 16-byte header (see [Wire protocol](../reference/protocol.md) for the format). Run the following in the browser console:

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

ws.onmessage = (e) => {
  const body = new Uint8Array(e.data, 16);
  console.log("recv:", new TextDecoder().decode(body));
};
ws.onopen = () => ws.send(encode(1, 1, "hello"));
```

The console prints `recv: hello`. Open another tab and run the same code; each page receives the other's messages.

## Next steps

- Send to only some sessions: [Broadcast and targeted send](../how-to/broadcast.md)
- Learn about each configuration option: [Configuration](../reference/config.md)
- Tuning for tens of thousands of connections: [Tune memory for connection scale](../how-to/tune-for-scale.md)
- Complete examples (chat, collaborative mascot): [examples/](../../examples/README.md)
