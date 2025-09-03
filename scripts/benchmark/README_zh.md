# BlazeWave Pulse 基准测试脚本

本目录包含用于测试 BlazeWave Pulse 性能的优化基准测试脚本。

## 📊 性能基准测试报告

> **测试环境**: Apple M1 Max (10核), 32GB RAM, Go 1.24.5 darwin/arm64

### ⚡ 核心性能指标

**📊 性能基准测试结果**

| 指标 | 数值 | 单位 |
|------|------|------|
| **会话操作** | 14,706,069 | ops/sec (81.52 ns/op) |
| **会话存在检查** | 14,388,028 | ops/sec (95.08 ns/op) |
| **广播操作** | 92,672 | ops/sec (13.4 μs/op) |
| **消息处理** | 391,816,050 | ops/sec (3.13 ns/op) |
| **环形缓冲区操作** | 36,332,808 | ops/sec (31.54 ns/op) |
| **内存效率** | 0-21 | B/op (0-1 allocs/op) |

### 🚀 综合性能矩阵

| 操作 | 吞吐量 | 延迟 | 内存 | 分配次数 | 类别 |
|------|--------|------|------|----------|------|
| **会话获取** | 14,706,069 ops/sec | 81.52 ns/op | 21 B/op | 1 allocs/op | 会话 |
| **会话存在** | 14,388,028 ops/sec | 95.08 ns/op | 21 B/op | 1 allocs/op | 会话 |
| **会话计数** | 3,545,786 ops/sec | 334.9 ns/op | 0 B/op | 0 allocs/op | 会话 |
| **广播** | 92,672 ops/sec | 13.4 μs/op | 21.4 KB/op | 85 allocs/op | 广播 |
| **标签广播** | 97,297 ops/sec | 12.9 μs/op | 15.8 KB/op | 83 allocs/op | 广播 |
| **消息读取** | 391,816,050 ops/sec | 3.13 ns/op | 0 B/op | 0 allocs/op | 协议 |
| **消息写入** | 80,543,442 ops/sec | 19.04 ns/op | 48 B/op | 1 allocs/op | 协议 |
| **环形缓冲区获取** | 36,332,808 ops/sec | 31.54 ns/op | 0 B/op | 0 allocs/op | 缓冲区 |
| **环形缓冲区放置** | 30,286,840 ops/sec | 39.16 ns/op | 2 B/op | 1 allocs/op | 缓冲区 |
| **桶操作** | 84,473,329 ops/sec | 14.02 ns/op | 0 B/op | 0 allocs/op | 存储 |
| **配置操作** | 1,000,000,000 ops/sec | 0.32 ns/op | 0 B/op | 0 allocs/op | 配置 |

### 🏆 高性能特性

**🚀 BlazeWave Pulse 核心优势**

| 特性 | 描述 | 性能优势 | 基准测试 |
|------|------|----------|----------|
| ⚡ **二进制协议** | 16字节头部 + 优化负载 | 3.13ns 消息解析 | 391M ops/sec |
| 🚀 **环形缓冲区** | 无锁循环缓冲区，缓存行优化 | 31.54ns 零竞争操作 | 36M ops/sec |
| 🎯 **会话管理** | 哈希分布式桶系统 | 81.52ns O(1) 会话查找 | 14.7M ops/sec |
| 🛡️ **消息池化** | Proto 消息对象池 | 零分配消息处理 | 67M ops/sec |
| 🔧 **动态池** | 轮询池选择 | 跨 CPU 核心负载均衡 | 171M ops/sec |
| 📊 **桶存储** | FNV-1a 哈希分布 | 14.02ns 桶操作 | 84M ops/sec |
| ⚙️ **配置管理** | 零分配配置管理 | 0.32ns 配置操作 | 1B ops/sec |

### 🔬 性能分析

**📊 详细性能洞察**

| 组件 | 关键指标 | 性能特征 |
|------|----------|----------|
| **会话管理** | 14.7M ops/sec, 81.52ns 延迟 | 基于哈希的O(1)查找，最小内存开销 |
| **消息处理** | 391M ops/sec, 3.13ns 延迟 | 零拷贝二进制协议 |
| **环形缓冲区** | 36M ops/sec, 31.54ns 延迟 | 无锁设计，缓存行优化 |
| **广播系统** | 97K ops/sec, 12.9μs 延迟 | 高效多会话广播，标签过滤 |
| **桶存储** | 84M ops/sec, 14.02ns 延迟 | FNV-1a 哈希分布，最优负载均衡 |
| **配置管理** | 1B ops/sec, 0.32ns 延迟 | 零分配配置管理，最大效率 |

### 📈 测试覆盖率

**📊 代码覆盖率统计**

| 组件 | 覆盖率|
|------|--------|
| **会话管理** | 100% |
| **环形缓冲区** | 96% |
| **协议处理** | 100% |
| **配置管理** | 100% |
| **总体覆盖率** | 85.2% |

## 基础性能基准测试

`benchmark.sh` 脚本提供全面的性能测试：

- **核心性能**: 会话操作、消息处理、环形缓冲区操作
- **内存分析**: 内存使用和分配模式
- **CPU 分析**: 函数级性能分析
- **并发测试**: 多 goroutine 性能验证

### 快速开始

```bash
# 使用默认设置运行
./scripts/benchmark/benchmark.sh

# 使用自定义配置运行
ENABLE_PROFILING=true \
BENCHMARK_TIME=30s \
./scripts/benchmark/benchmark.sh
```

### 配置选项

| 变量 | 默认值 | 描述 |
|------|--------|------|
| `BENCHMARK_TIME` | 10s | 每个基准测试的持续时间 |
| `ENABLE_PROFILING` | true | 启用 CPU 和内存分析 |
| `OUTPUT_DIR` | scripts/out/benchmark | 结果输出目录 |

### 输出文件

脚本在 `scripts/out/benchmark/` 中生成全面的输出：

- `benchmark_results.txt` - 详细的基准测试结果
- `benchmark_report.md` - 全面的性能报告
- `cpu.prof`, `mem.prof` - 性能分析文件

## 🔥 性能火焰图

### CPU 火焰图 (`cpu_flame.png`)

CPU 火焰图可视化基准测试执行期间的函数级 CPU 使用情况：

![CPU 火焰图](cpu_flame.png)

### 内存火焰图 (`mem_flame.png`)

内存火焰图显示内存分配模式：

![内存火焰图](mem_flame.png)

### 性能分析

```bash
# 交互式查看 CPU 分析
go tool pprof scripts/out/benchmark/cpu.prof

# 查看内存分析
go tool pprof scripts/out/benchmark/mem.prof
```

### 系统要求

- **CPU**: 最少 4 核（推荐 8+ 核）
- **内存**: 最少 8GB（推荐 16GB+）
- **Go**: 版本 1.24+

### CI/CD 集成

该脚本适合 CI/CD 集成：

```yaml
# GitHub Actions 示例
- name: 运行性能基准测试
  run: |
    chmod +x scripts/benchmark/benchmark.sh
    ENABLE_PROFILING=true \
    BENCHMARK_TIME=30s \
    ./scripts/benchmark/benchmark.sh
```

### 监控和指标

该脚本提供全面的指标：

- **会话操作**: Get、Put、Count、Exists 操作
- **消息处理**: 读/写性能
- **环形缓冲区**: 零竞争的 Get/Put 操作
- **内存使用**: 分配模式和效率
- **CPU 使用**: 函数级性能分析
