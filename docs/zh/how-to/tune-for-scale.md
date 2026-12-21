# 按连接规模调内存

[English](../../how-to/tune-for-scale.md) | 中文

本页告诉你在上万到几十万连接时，该改哪些配置、怎么估算内存。每连接内存由什么构成，见 [性能特性](../understanding/performance.md#每连接内存)。

## 先估算

服务端每条连接的常驻内存（Go 堆加栈，不含内核），按 20 万连接实测：

| 配置 | 堆 | 栈 | 合计 |
| --- | --- | --- | --- |
| 默认 | 10.9 KiB | 4.0 KiB | 14.9 KiB |
| `ReadBufferSize: 2048` + `DiscardRequest: true` | 7.3 KiB | 4.0 KiB | 11.3 KiB |

再加上内核里每条 TCP 连接约 3–5 KiB（估算值，Linux 上尚未实测）。持续广播期间，Go 的 GC 会让堆峰值达到存活堆的约 2 倍，见下文 `GOMEMLIMIT`。

例：20 万连接、默认配置，存活约 3 GB，GC 峰值约 5–6 GB，加内核约 1 GB。

## 消息小时，调小读缓冲

如果客户端发来的消息基本在 2 KiB 以内：

```go
cfg := blazewavepulse.DefaultConfig()
cfg.ReadBufferSize = 2048
pulse := blazewavepulse.NewBlazeWavePulse(cfg)
```

每连接常驻的读缓冲从 4 KiB 降到 2 KiB。比缓冲大的帧照样能完整读到，只是要多读几次。如果你用 `WithBlazeWavePulsePool` 传入自己的缓冲池，这个配置不生效，读缓冲大小由你的池决定。

## 不需要原始请求时，丢弃它

```go
cfg.DiscardRequest = true
```

默认每个会话都保留握手时的 `*http.Request`（请求头、URL、context），每连接约 1.5 KiB。设置后 `Session.Request()` 返回 nil。需要用到请求里的信息时，在 `HandleRequestWithProperties` 里先取出来放进 `metaData`：

```go
meta := map[string]any{
	"uid": r.URL.Query().Get("uid"),
	"ip":  r.Header.Get("X-Forwarded-For"),
}
pulse.HandleRequestWithProperties(w, r, nil, meta)
```

之后在回调里用 `session.Get("uid")` 读取。

## 给 GC 设上限

在 systemd 或容器里设置环境变量：

```sh
GOMEMLIMIT=16GiB   # 32 GB 机器；16 GB 机器用 8GiB
GOGC=200
```

`GOMEMLIMIT` 是软上限，堆接近它时 GC 会更积极，避免进程被 OOM 杀掉。`GOGC=200` 让 GC 次数减半，峰值仍受 `GOMEMLIMIT` 约束。不要用 `GOGC=off` 只靠 `GOMEMLIMIT`：存活堆接近上限时 GC 会一直运行，把 CPU 占满。

## 心跳间隔

```go
cfg.HeartbeatInterval = 25 * time.Second
cfg.HeartbeatTimeout = 10 * time.Second
```

默认 8 s。连接很多时可以放宽到 25–30 s：20 万连接每 30 s 一次心跳，约 6,700 次/s，开销可以忽略。如果前面有负载均衡，心跳间隔必须小于它的空闲超时，否则连接会被负载均衡悄悄断开。

## 出站队列

```go
cfg.SessionConfig.RingConfig.RingSize = 8      // 初始槽数，向上取 2 的幂
cfg.SessionConfig.RingConfig.MaxRingSize = 1024 // 满了翻倍，最多到这里
```

默认值适合大多数场景。初始 8 个槽每个 24 B，只有对端读得慢、消息积压时才会翻倍扩容；扩容后队列空了会缩回初始大小。只有在突发广播时频繁看到 `ErrRingFull`，才需要调大 `MaxRingSize`。

## 接下来

- 操作系统和 systemd 的配置：[在 Ubuntu 24.04 上部署](deploy-linux.md)
- 所有配置项：[配置](../reference/config.md)
