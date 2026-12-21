# 线上协议

[English](../../reference/protocol.md) | 中文

Pulse 的每条消息是一个 WebSocket **二进制**消息，载荷由 16 字节头和 body 组成。不支持文本消息。

## 消息格式

所有整数都是大端序。

| 偏移 | 长度 | 字段 | 说明 |
| --- | --- | --- | --- |
| 0 | 4 | `packLen` | 头加 body 的总长度，即 `16 + len(body)` |
| 4 | 2 | `headerLen` | 固定为 16，其他值会被拒绝 |
| 6 | 2 | `ver` | 版本，对应 `Proto.Version` 的低 16 位 |
| 8 | 4 | `op` | 操作码，对应 `Proto.Operation`，含义由应用定义 |
| 12 | 4 | `seq` | 序号，对应 `Proto.Sequence`，含义由应用定义 |
| 16 | `packLen - 16` | `body` | 应用数据 |

```text
0               4       6       8               12              16
+---------------+-------+-------+---------------+---------------+------------
|    packLen    | hLen  |  ver  |      op       |      seq      |  body ...
+---------------+-------+-------+---------------+---------------+------------
```

## 服务端写出的完整帧

服务端发出的帧就是 WebSocket 帧头后面接上述载荷：

```text
+--------------------+---------------------------+---------+
| WS 帧头 2/4/10 B   | 16 字节头                 | body    |
| 0x82 + 长度        |                           |         |
+--------------------+---------------------------+---------+
```

`0x82` 表示 FIN=1、opcode=2（二进制）。服务端帧不加掩码。广播时这一整块只编码一次，所有目标会话共享。

## 校验规则

服务端收到消息时：

| 条件 | 结果 |
| --- | --- |
| 载荷不足 16 字节 | `ErrProtoPackLen`，消息被丢弃 |
| `packLen` 小于 0 或大于 `16 + MaxBodySize`（4112） | `ErrProtoPackLen` |
| `headerLen` 不等于 16 | `ErrProtoHeaderLen` |
| `packLen` 小于 16，或大于实际收到的字节数 | `ErrProtoPackLen` |
| `packLen` 等于 16 | `Body` 为 nil |
| 实际收到的字节数大于 `packLen` | 多出的字节被忽略 |

解析失败时，错误先交给 `OnError` 回调，然后连接被关闭。

## 上限

| 方向 | body 上限 |
| --- | --- |
| 入站 | `MaxBodySize` = 4096 B |
| 出站 | 不检查。对端如果也用 Pulse 协议解析，超过 4096 B 的消息会被它拒绝 |

## Go 端编解码

```go
var p blazewavepulse.Proto
if err := p.ReadBinary(payload); err != nil { ... } // p.Body 指向 payload，不拷贝

p.Init(1, 2, 3, body) // 拷贝一份 body，返回后可复用 body
```
