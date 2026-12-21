# 快速上手

[English](../../start/quickstart.md) | 中文

本页带你搭一个最小的广播服务：浏览器连上来后，任何一个客户端发出的消息都会转发给所有在线客户端。做完大约需要 10 分钟。

## 准备

- Go 1.27 或更高版本。

新建一个模块并添加依赖：

```sh
mkdir pulse-demo && cd pulse-demo
go mod init pulse-demo
go get github.com/heyehang/blazewave-pulse/v2
```

## 第 1 步：写服务端

新建 `main.go`：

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
		// p.Body 在回调返回后会被下一条消息覆盖；Broadcast 会先拷贝一份。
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

`HandleRequest` 完成握手后立即返回。连接由 BlazeWave 的事件读循环持有，handler 返回后连接仍然存活，不要在 handler 里关闭它。

## 第 2 步：运行

```sh
go run .
```

看到 `listening on :8080` 就说明服务已经起来。

## 第 3 步：用浏览器发一条消息

Pulse 只收发二进制消息，每条消息前面有 16 字节的头（格式见 [线上协议](../reference/protocol.md)）。在浏览器控制台里执行：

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

控制台会打印 `recv: hello`。再开一个标签页执行同样的代码，两个页面都会收到对方的消息。

## 接下来

- 只发给部分会话：[广播与定向发送](../how-to/broadcast.md)
- 了解每个配置项：[配置](../reference/config.md)
- 上万连接时怎么调：[按连接规模调内存](../how-to/tune-for-scale.md)
- 完整示例（聊天、协作吉祥物）：[examples/](../../../examples/README.md)
