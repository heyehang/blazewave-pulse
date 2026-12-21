# BlazeWave Pulse

[![Go Version](https://img.shields.io/badge/Go-1.27+-00ADD8?style=flat&logo=go&logoColor=white)](https://golang.org)
[![License](https://img.shields.io/badge/License-Apache%202.0-blue.svg)](LICENSE.txt)
[![Built on BlazeWave](https://img.shields.io/badge/Built%20on-BlazeWave-orange.svg)](https://github.com/heyehang/blazewave)

[English](README.md) | 中文

BlazeWave Pulse 是 Go 的 WebSocket 服务端框架，把一份编码好的帧广播给大量会话。

## 安装

```sh
go get github.com/heyehang/blazewave-pulse/v2
```

## 特点

- 广播只编码一次：所有目标会话共享一份引用计数帧
- 不给每条连接开写 goroutine：共享写 worker 每次最多合并 16 帧 / 64 KiB，一次 `WriteFrames` 写出
- 慢客户端转到单独的 worker 池，[写停滞](docs/zh/reference/errors-and-stats.md)超时后关闭
- [发送](docs/zh/how-to/broadcast.md)给所有人、除自己外的所有人、一组会话 key 或会话 tag
- 会话增删 O(1)；全量快照在广播时按需重建，tag 走反向索引
- 会话在读循环启动前登记，第一条消息一定能找到会话
- [16 字节二进制协议](docs/zh/reference/protocol.md)，解析时做越界校验
- 每连接默认约 15 KiB，[按规模调优](docs/zh/how-to/tune-for-scale.md)后约 11 KiB
- [统计](docs/zh/reference/errors-and-stats.md)：会话数、队列扩容与写满、写错误、写停滞
- Ubuntu 24.04 [部署指南](docs/zh/how-to/deploy-linux.md)
- 除 BlazeWave 外没有第三方运行时依赖

架构、时序和每连接内存见 [架构与时序](docs/zh/understanding/architecture.md) 和 [数据结构](docs/zh/understanding/data-structures.md)。

## 路线图

- [ ] 在 Linux 物理机上用 TCP 压测，并和其他框架同机对比（[计划](bench/zh/results/2026-12-20-linux-plan.md)）
- [ ] 出站 body 也受 `MaxBodySize` 限制
- [ ] 降低低速率下每条消息的 CPU（[详情](docs/zh/understanding/performance.md)）

## 示例

示例在 `examples` 目录里运行，都用 16 字节二进制协议，body 是 JSON。

| [聊天](examples/chat/) | [共享吉祥物](examples/shared-mascot/) |
| --- | --- |
| ![聊天示例](examples/chat/static/chat_example.gif) | ![共享吉祥物示例](examples/shared-mascot/static/mascot.gif) |
| `cd examples && go run ./chat`，打开 <http://localhost:8880> | `cd examples && go run ./shared-mascot`，打开 <http://localhost:8881> |
| 群聊，自动分配用户名，加入、离开有系统通知，断线自动重连 | 多人用鼠标跟随或拖动控制同一个 Go 吉祥物，位置实时同步 |

### 服务端

```go
pulse := blazewavepulse.New()

pulse.OnConnect(func(ctx context.Context, s *blazewavepulse.Session) error {
	log.Printf("connected: %s", s.Key())
	return nil
})

pulse.OnBinaryMessage(func(ctx context.Context, s *blazewavepulse.Session, p *blazewavepulse.Proto) error {
	// p.Body 会被下一条消息覆盖；Broadcast 会先拷贝一份。
	return pulse.Broadcast(ctx, p)
})

http.HandleFunc("/ws", func(w http.ResponseWriter, r *http.Request) {
	// HandleRequest 握手完成即返回，会话继续存活。
	if err := pulse.HandleRequest(w, r); err != nil {
		log.Printf("upgrade: %v", err)
	}
})
log.Fatal(http.ListenAndServe(":8080", nil))
```

### 客户端（浏览器）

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

完整步骤见 [快速上手](docs/zh/start/quickstart.md)。

## 对比

### BlazeWave

需要文本消息、自定义线上格式、Go 客户端，或不需要会话的逐连接逻辑时，直接用 [BlazeWave](https://github.com/heyehang/blazewave)。Pulse 在它之上增加了会话表、二进制协议和共享帧广播引擎。

### 每个客户端一个写 goroutine 的 hub 模式

常见的 hub 模式（如 [gorilla/websocket 聊天示例](https://github.com/gorilla/websocket/tree/main/examples/chat)）给每个客户端一个发送通道和一个写 goroutine，每个写 goroutine 为自己的连接单独组帧。Pulse 一次广播只编码一次，所有会话共享这份帧，由固定数量的 worker 写出。两者还没有同机对比过。

## 性能概览

Apple M1 Max，服务端 4 核，Unix socket，64 B 全量广播：

| 指标 | 数值 |
| --- | --- |
| 吞吐拐点 | 1024–4096 连接约 61 万次投递/s；10 万连接 50–60 万次/s；20 万连接约 40 万次/s |
| 到达 p99 | 1024 连接 × 400/s：3.0 ms |
| 每连接内存 | 14.9 KiB（默认），11.3 KiB（低内存配置） |
| 长稳 | 1 万连接 30 分钟、20 万连接 10 分钟，零丢失、无泄漏 |

还没有在 Linux 物理机上用 TCP 测过。详见 [压测](bench/zh/README.md) 和 [性能特性](docs/zh/understanding/performance.md)。

## 文档

| | |
| --- | --- |
| [快速上手](docs/zh/start/quickstart.md) | 第一次用 Pulse |
| [操作指南](docs/zh/README.md) | 广播与定向发送、按连接规模调内存、在 Ubuntu 24.04 上部署、运行压测 |
| [参考](docs/zh/reference/api.md) | API、配置、线上协议、错误与统计、压测环境变量 |
| [原理](docs/zh/understanding/architecture.md) | 架构与时序、数据结构、性能特性、设计取舍 |
| [压测](bench/zh/README.md) | 方法、判定规则、历次结果 |
| [版本变化](CHANGES_zh.md) | 改动、修复、已知问题 |

## 许可证

[Apache 2.0](LICENSE.txt)
