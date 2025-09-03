# 🔥 BlazeWave Pulse

[![Go Version](https://img.shields.io/badge/Go-1.24+-00ADD8?style=flat&logo=go&logoColor=white)](https://golang.org)
[![License](https://img.shields.io/badge/License-Apache%202.0-blue.svg)](LICENSE.txt)
[![Test Coverage](https://img.shields.io/badge/Coverage-85.2%25-brightgreen.svg)](https://github.com/heyehang/blazewave-pulse)
[![BlazeWave](https://img.shields.io/badge/Built%20on-BlazeWave%20v1.2.0-orange.svg)](https://github.com/heyehang/blazewave)

> **超高性能、事件驱动的 WebSocket 服务器框架** 🚀

[English](README.md) | [中文](README_zh.md)

## 📖 简介

BlazeWave Pulse 是基于 [BlazeWave](https://github.com/heyehang/blazewave) 构建的生产就绪 WebSocket 服务器框架。它提供企业级实时通信能力，具有二进制协议优化、智能会话管理和全面的广播功能。

### BlazeWave vs BlazeWave Pulse

**BlazeWave** 是一个高性能、事件驱动的 WebSocket 库，设计为网络基础设施层。它提供核心网络原语、零拷贝 I/O 操作和底层 WebSocket 协议处理。BlazeWave 专注于原始性能和最小开销，为开发者提供 WebSocket 通信的基础构建块。

**BlazeWave Pulse** 是基于 BlazeWave 构建的企业级应用框架。它提供更高级的抽象，包括会话管理、广播系统、事件处理和生产就绪功能。BlazeWave 处理网络传输层，而 BlazeWave Pulse 处理应用逻辑层。

BlazeWave Pulse 不是为了取代 BlazeWave，而是为开发者提供一个即用型解决方案来构建实时应用。它利用 BlazeWave 的性能优势，同时添加生产部署所需的企业功能。开发者可以使用 BlazeWave Pulse 快速构建聊天系统、实时协作工具、直播应用和其他基于 WebSocket 的服务，而无需处理底层网络复杂性。

## ✨ 特性

- **🚀 超高性能**: 基于 BlazeWave 零拷贝架构，通过最小化内存分配、减少 GC 压力和优化 I/O 操作实现卓越性能
- **⚡ 智能内存管理**: 缓存行对齐的无锁环形缓冲区，动态池选择实现跨 CPU 核心的负载均衡
- **🎯 事件驱动架构**: 直观且灵活的事件系统，支持中间件，简化实时应用开发流程
- **🛡️ 生产就绪**: 哈希分布式桶会话管理（FNV-1a 算法），内置心跳机制，确保连接健康
- **🔧 开发者友好**: 简洁且类型安全的 API，二进制协议优化，丰富的示例和演示
- **🌐 实时广播**: 多种广播策略（全部、标签、特定会话），支持会话元数据和标签系统
- **📊 连接管理**: 统一处理 WebSocket 连接生命周期，协议符合性保证，优雅的错误处理

### 🏗️ 架构组件

**🏗️ BlazeWave Pulse 架构设计**

```
┌─────────────────────────────────────────────────────────────────────────────┐
│                        BlazeWave Pulse 核心架构                             │
├─────────────────────────────────────────────────────────────────────────────┤
│                                                                             │
│  ┌─────────────────┐    ┌─────────────────┐    ┌──────────────────┐         │
│  │  应用层         │    │  会话层         │    │  协议层          │         │
│  │ • 事件系统      │◄──►│ • 桶管理        │◄──►│ • 二进制协议     │         │
│  │ • 广播系统      │    │ • 环形缓冲区    │    │ • 消息池         │         │
│  │ • 中间件        │    │ • 哈希分布      │    │ • 零拷贝 I/O     │         │
│  └─────────────────┘    └─────────────────┘    └──────────────────┘         │
│           │                       │                       │                 │
│           ▼                       ▼                       ▼                 │
│  ┌─────────────────┐    ┌─────────────────┐    ┌──────────────────┐         │
│  │  基础设施       │    │  优化层         │    │  网络层          │         │
│  │ • 动态池        │    │ • 轮询选择      │    │ • BlazeWave 核心 │         │
│  │ • 负载均衡      │    │ • 缓存行对齐    │    │ • WebSocket      │         │
│  │ • 零竞争        │    │ • 无锁设计      │    │ • HTTP 升级      │         │
│  └─────────────────┘    └─────────────────┘    └──────────────────┘         │
│                                                                             │
└─────────────────────────────────────────────────────────────────────────────┘
```

## 📦 安装

```bash
go get github.com/heyehang/blazewave-pulse
```

## 🚀 快速开始

### 基础服务器设置

```go
package main

import (
    "context"
    "log"
    "net/http"
    "github.com/heyehang/blazewave-pulse"
)

func main() {
    // 使用默认配置创建 BlazeWave Pulse 服务器
    pulse := blazewavepulse.New()
    
    // 注册事件处理器
    pulse.OnConnect(func(ctx context.Context, session *blazewavepulse.Session) error {
        log.Printf("新会话连接: %s", session.Key())
        return nil
    })
    
    pulse.OnBinaryMessage(func(ctx context.Context, session *blazewavepulse.Session, proto *blazewavepulse.Proto) error {
        log.Printf("收到消息: op=%d, seq=%d, body=%s", 
            proto.Operation, proto.Sequence, string(proto.Body))
        
        // 回显给所有会话
        return pulse.Broadcast(ctx, proto)
    })
    
    pulse.OnClose(func(ctx context.Context, session *blazewavepulse.Session, code blazewave.StatusCode, reason string) error {
        log.Printf("会话断开: %s", session.Key())
        return nil
    })
    
    // 设置 HTTP 处理器
    http.HandleFunc("/ws", func(w http.ResponseWriter, r *http.Request) {
        if err := pulse.HandleRequest(w, r); err != nil {
            log.Printf("WebSocket 升级失败: %v", err)
        }
    })
    
    log.Println("BlazeWave Pulse 服务器启动在 :8080")
    log.Fatal(http.ListenAndServe(":8080", nil))
}
```

### 高级配置

```go
package main

import (
    "time"
    "github.com/heyehang/blazewave-pulse"
)

func main() {
    // 自定义配置
    config := &blazewavepulse.Config{
        BucketCount:       64,                    // 64 个桶，更好的分布
        HeartbeatInterval: 30 * time.Second,      // 30秒心跳间隔
        HeartbeatTimeout:  10 * time.Second,      // 10秒心跳超时
        SessionConfig: &blazewavepulse.SessionConfig{
            WriteLoopSleepDuration: 50 * time.Microsecond, // 优化的睡眠时间
            RingConfig: &blazewavepulse.RingConfig{
                RingSize: 15, // 更大的环形缓冲区，适用于高吞吐量场景
            },
        },
    }
    
    // 使用自定义配置创建服务器
    pulse := blazewavepulse.NewBlazeWavePulse(config)
    
    // ... 其余设置
}
```

### 广播示例

```go
// 广播给所有会话
proto := &blazewavepulse.Proto{
    Version:   1,
    Operation: 1, // MESSAGE
    Sequence:  1,
    Body:      []byte(`{"message": "你好，世界！"}`),
}
pulse.Broadcast(ctx, proto)

// 广播给特定会话
sessionKeys := []string{"session1", "session2", "session3"}
pulse.BroadcastToSessionKeys(ctx, proto, sessionKeys)

// 广播给具有特定标签的会话
pulse.BroadcastToSessionTags(ctx, proto, "premium", "vip")

// 广播给除指定会话外的所有会话
pulse.BroadcastOthers(ctx, proto, "excludeSessionKey")

// 发送给特定会话
pulse.SendToSessionKey(ctx, "targetSessionKey", proto)
```

## 📊 性能基准测试

详细的性能基准测试报告、性能指标和火焰图分析，请参考：

**[📊 完整性能基准测试报告](./scripts/benchmark/README_zh.md)**


## 🔧 API 参考

### 核心类型

```go
// BlazeWavePulse - 主服务器实例
type BlazeWavePulse struct { ... }

// Session - 表示客户端会话
type Session struct { ... }

// Proto - 二进制协议消息
type Proto struct {
    Version   int32  `json:"ver"`
    Operation int32  `json:"op"`
    Sequence  int32  `json:"seq"`
    Body      []byte `json:"body"`
}

// Config - 服务器配置
type Config struct {
    BucketCount       int
    HeartbeatInterval time.Duration
    HeartbeatTimeout  time.Duration
    SessionConfig     *SessionConfig
}
```

### 关键方法

```go
// 服务器生命周期
func New() *BlazeWavePulse
func NewBlazeWavePulse(config *Config, options ...BlazeWavePulseOption) *BlazeWavePulse

// 请求处理
func (bwp *BlazeWavePulse) HandleRequest(w http.ResponseWriter, r *http.Request) error
func (bwp *BlazeWavePulse) HandleRequestWithProperties(w http.ResponseWriter, r *http.Request, tags map[string]struct{}, metaData map[string]any) error

// 广播
func (bwp *BlazeWavePulse) Broadcast(ctx context.Context, proto *Proto) error
func (bwp *BlazeWavePulse) BroadcastOthers(ctx context.Context, proto *Proto, excludeSessionKey string) error
func (bwp *BlazeWavePulse) BroadcastToSessionKeys(ctx context.Context, proto *Proto, sessionKeys []string, tags ...string) error
func (bwp *BlazeWavePulse) BroadcastToSessionTags(ctx context.Context, proto *Proto, tags ...string) error

// 会话管理
func (bwp *BlazeWavePulse) GetSession(key string) (*Session, bool)
func (bwp *BlazeWavePulse) CloseSession(key string)
func (bwp *BlazeWavePulse) GetSessionCount() int
func (bwp *BlazeWavePulse) GetAllSessions() map[string]*Session

// 事件处理器
func (bwp *BlazeWavePulse) OnConnect(handlers ...func(ctx context.Context, session *Session) error)
func (bwp *BlazeWavePulse) OnBinaryMessage(handlers ...func(ctx context.Context, session *Session, proto *Proto) error)
func (bwp *BlazeWavePulse) OnClose(handlers ...func(ctx context.Context, session *Session, code blazewave.StatusCode, reason string) error)
```

## 📚 可用 Demo

查看我们的交互式示例：

- **[聊天 Demo](./examples/chat/)**: 带用户管理的实时聊天应用
- ![Chat Demo](/examples/chat/static/chat_example.gif)
- **[共享吉祥物](./examples/shared-mascot/)**: 协作吉祥物移动演示
- ![Mascot Demo Animation](/examples/shared-mascot/static/mascot.gif)
- **[更多示例](./examples/README.md)**: 完整示例列表


## 🙏 致谢

- 基于 [BlazeWave](https://github.com/heyehang/blazewave) 构建 - 高性能 WebSocket 库
- 受现代实时通信模式启发
- 为生产级应用设计

## ⭐ Star 历史

[![Star History Chart](https://api.star-history.com/svg?repos=heyehang/blazewave-pulse&type=Date)](https://star-history.com/#heyehang/blazewave-pulse&Date)

---

<div align="center">

**BlazeWave Pulse** - 性能与实时相遇 ⚡

[![GitHub stars](https://img.shields.io/github/stars/heyehang/blazewave-pulse?style=social)](https://github.com/heyehang/blazewave-pulse)
[![GitHub forks](https://img.shields.io/github/forks/heyehang/blazewave-pulse?style=social)](https://github.com/heyehang/blazewave-pulse)

</div>