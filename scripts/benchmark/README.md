# BlazeWave Pulse Benchmark Scripts

This directory contains optimized benchmark scripts for testing BlazeWave Pulse performance.

## 📊 Performance Benchmark Report

> **Test Environment**: Apple M1 Max (10 cores), 32GB RAM, Go 1.24.5 darwin/arm64

### ⚡ Core Performance Metrics

**📊 Performance Benchmark Results**

| Metric | Value | Unit |
|--------|-------|------|
| **Session Operations** | 14,706,069 | ops/sec (81.52 ns/op) |
| **Session Existence Check** | 14,388,028 | ops/sec (95.08 ns/op) |
| **Broadcast Operations** | 92,672 | ops/sec (13.4 μs/op) |
| **Message Processing** | 391,816,050 | ops/sec (3.13 ns/op) |
| **Ring Buffer Operations** | 36,332,808 | ops/sec (31.54 ns/op) |
| **Memory Efficiency** | 0-21 | B/op (0-1 allocs/op) |

### 🚀 Comprehensive Performance Matrix

| Operation | Throughput | Latency | Memory | Allocations | Category |
|-----------|------------|---------|--------|-------------|----------|
| **Session Get** | 14,706,069 ops/sec | 81.52 ns/op | 21 B/op | 1 allocs/op | Session |
| **Session Has** | 14,388,028 ops/sec | 95.08 ns/op | 21 B/op | 1 allocs/op | Session |
| **Session Count** | 3,545,786 ops/sec | 334.9 ns/op | 0 B/op | 0 allocs/op | Session |
| **Broadcast** | 92,672 ops/sec | 13.4 μs/op | 21.4 KB/op | 85 allocs/op | Broadcast |
| **Tag Broadcast** | 97,297 ops/sec | 12.9 μs/op | 15.8 KB/op | 83 allocs/op | Broadcast |
| **Message Read** | 391,816,050 ops/sec | 3.13 ns/op | 0 B/op | 0 allocs/op | Protocol |
| **Message Write** | 80,543,442 ops/sec | 19.04 ns/op | 48 B/op | 1 allocs/op | Protocol |
| **Ring Buffer Get** | 36,332,808 ops/sec | 31.54 ns/op | 0 B/op | 0 allocs/op | Buffer |
| **Ring Buffer Set** | 30,286,840 ops/sec | 39.16 ns/op | 2 B/op | 1 allocs/op | Buffer |
| **Bucket Operations** | 84,473,329 ops/sec | 14.02 ns/op | 0 B/op | 0 allocs/op | Storage |
| **Config Operations** | 1,000,000,000 ops/sec | 0.32 ns/op | 0 B/op | 0 allocs/op | Config |

### 🏆 High-Performance Features

**🚀 BlazeWave Pulse Core Advantages**

| Feature | Description | Performance Advantage | Benchmark |
|---------|-------------|----------------------|-----------|
| ⚡ **Binary Protocol** | 16-byte header + optimized payload | 3.13ns message parsing | 391M ops/sec |
| 🚀 **Ring Buffer** | Lock-free circular buffer, cache-line optimized | 31.54ns zero-contention operations | 36M ops/sec |
| 🎯 **Session Management** | Hash-distributed bucket system | 81.52ns O(1) session lookup | 14.7M ops/sec |
| 🛡️ **Message Pooling** | Proto message object pool | Zero-allocation message processing | 67M ops/sec |
| 🔧 **Dynamic Pool** | Round-robin pool selection | Cross-CPU core load balancing | 171M ops/sec |
| 📊 **Bucket Storage** | FNV-1a hash distribution | 14.02ns bucket operations | 84M ops/sec |
| ⚙️ **Config Management** | Zero-allocation config management | 0.32ns config operations | 1B ops/sec |

### 🔬 Performance Analysis

**📊 Detailed Performance Insights**

| Component | Key Metrics | Performance Characteristics |
|-----------|-------------|---------------------------|
| **Session Management** | 14.7M ops/sec, 81.52ns latency | Hash-based O(1) lookup, minimal memory overhead |
| **Message Processing** | 391M ops/sec, 3.13ns latency | Zero-copy binary protocol |
| **Ring Buffer** | 36M ops/sec, 31.54ns latency | Lock-free design, cache-line optimization |
| **Broadcast System** | 97K ops/sec, 12.9μs latency | Efficient multi-session broadcast, tag filtering |
| **Bucket Storage** | 84M ops/sec, 14.02ns latency | FNV-1a hash distribution, optimal load balancing |
| **Config Management** | 1B ops/sec, 0.32ns latency | Zero-allocation config management, maximum efficiency |

### 📈 Test Coverage

**📊 Code Coverage Statistics**

| Component | Coverage |
|-----------|----------|
| **Session Management** | 100% |
| **Ring Buffer** | 96% |
| **Protocol Handling** | 100% |
| **Configuration** | 100% |
| **Overall Coverage** | 85.2% |

## Basic Performance Benchmarks

The `benchmark.sh` script provides comprehensive performance testing:

- **Core Performance**: Session operations, message processing, ring buffer operations
- **Memory Analysis**: Memory usage and allocation patterns
- **CPU Profiling**: Function-level performance analysis
- **Concurrent Testing**: Multi-goroutine performance validation

### Quick Start

```bash
# Run with default settings
./scripts/benchmark/benchmark.sh

# Run with custom configuration
ENABLE_PROFILING=true \
BENCHMARK_TIME=30s \
./scripts/benchmark/benchmark.sh
```

### Configuration Options

| Variable | Default | Description |
|----------|---------|-------------|
| `BENCHMARK_TIME` | 10s | Duration for each benchmark |
| `ENABLE_PROFILING` | true | Enable CPU and memory profiling |
| `OUTPUT_DIR` | scripts/out/benchmark | Output directory for results |

### Output Files

The script generates comprehensive output in `scripts/out/benchmark/`:

- `benchmark_results.txt` - Detailed benchmark results
- `benchmark_report.md` - Comprehensive performance report
- `cpu.prof`, `mem.prof` - Performance profiles

## 🔥 Performance Flame Graphs

### CPU Flame Graph (`cpu_flame.png`)

The CPU flame graph visualizes function-level CPU usage during benchmark execution:

![CPU Flame Graph](cpu_flame.png)

### Memory Flame Graph (`mem_flame.png`)

The memory flame graph shows memory allocation patterns:

![Memory Flame Graph](mem_flame.png)

### Performance Analysis

```bash
# View CPU profile interactively
go tool pprof scripts/out/benchmark/cpu.prof

# View memory profile
go tool pprof scripts/out/benchmark/mem.prof


### System Requirements

- **CPU**: Minimum 4 cores (8+ recommended)
- **Memory**: Minimum 8GB (16GB+ recommended)
- **Go**: Version 1.24+

### Integration with CI/CD

The script is suitable for CI/CD integration:

```yaml
# GitHub Actions example
- name: Run Performance Benchmarks
  run: |
    chmod +x scripts/benchmark/benchmark.sh
    ENABLE_PROFILING=true \
    BENCHMARK_TIME=30s \
    ./scripts/benchmark/benchmark.sh
```

### Monitoring and Metrics

The script provides comprehensive metrics:

- **Session Operations**: Get, Put, Count, Exists operations
- **Message Processing**: Read/Write performance
- **Ring Buffer**: Get/Put operations with zero-contention
- **Memory Usage**: Allocation patterns and efficiency
- **CPU Usage**: Function-level performance analysis
