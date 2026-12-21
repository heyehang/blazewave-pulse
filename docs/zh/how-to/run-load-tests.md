# 运行压测

[English](../../how-to/run-load-tests.md) | 中文

本页给出在本机或 Linux 服务器上重现压测的命令。场景含义和历次结果见 [bench/](../../../bench/zh/README.md)，环境变量的完整列表见 [压测环境变量](../reference/load-test-env.md)。

压测代码都在 `load` build tag 下，普通 `go test` 不会编译它们。

## 微基准（不建连接）

```sh
go test -run '^$' -bench 'BenchmarkBroadcastFanout|BenchmarkSendBinary|BenchmarkManagerChurn' -benchmem -benchtime=200ms .
```

## 本机压测（服务端和客户端在同一台机器）

服务端是测试进程本身，客户端是它启动的子进程。macOS 的回环 TCP 在每秒 20–40 万包就到内核上限，测组件容量时请用 Unix socket：

```sh
export LOAD_NET=unix
```

### 找拐点

```sh
LOAD_NET=unix LOAD_CLIENTS=2 LOAD_RAMP_CONNS=1024,4096 \
  go test -tags load -count=1 -timeout 30m -run '^TestBaselineRamp$' -v .
```

每个连接数档位从低到高加速率，命中拐点规则后复跑一次确认，再换下一个档位。日志里 `knee conns=... reason=...` 就是结果。

### 连接规模

```sh
LOAD_NET=unix LOAD_CLIENTS=4 LOAD_DIAL_CONCURRENCY=256 LOAD_SCALE_CONNS=200000 LOAD_SCALE_ROUNDS=5 \
  go test -tags load -count=1 -timeout 60m -run '^TestLoadScale$' -v .
```

`scale_summary` 一行给出建连耗时和每连接堆、栈。

### 长稳

```sh
LOAD_NET=unix LOAD_CLIENTS=2 LOAD_SOAK_CONNS=10000 LOAD_SOAK_RATE=20 LOAD_SOAK=30m LOAD_SOAK_WINDOW=30s \
  go test -tags load -count=1 -timeout 60m -run '^TestBaselineSoak$' -v .
```

`soak drift` 几行给出首尾三分之一的变化和谷底。看谷底是否抬升，不要只看中位数：GC 锯齿会让中位数来回摆。

### 连接变动

```sh
LOAD_NET=unix LOAD_CLIENTS=4 LOAD_CHURN_STEADY=200000 LOAD_CHURN_BROADCAST_RATE=1 \
  LOAD_CHURN_SECONDS=60 LOAD_CHURN_RATE=1000 LOAD_CLIENT_TIMEOUT=900s \
  go test -tags load -count=1 -timeout 60m -run '^TestBaselineChurn$' -v .
```

## 大连接数前要放宽的系统限制

macOS（重启后恢复）：

```sh
sudo sysctl -w kern.maxfiles=1048576 kern.maxfilesperproc=524288 kern.ipc.somaxconn=4096
```

Linux：

```sh
sudo sh bench/server-tune.sh apply      # 只在运行时修改，revert 可以恢复
ulimit -n 2097152
```

## 多进程、多机器：`pulse-bench`

服务端、客户端、连接变动分成独立进程，可以放在不同机器上，支持跨机器时钟校正：

```sh
go build -tags load -o pulse-bench ./cmd/pulse-bench

# 服务端机器
taskset -c 0-7 ./pulse-bench server -procs 8 -addr 0.0.0.0:8080 -ctl 0.0.0.0:8081

# 客户端机器（协调端），地址写 IP
./pulse-bench run -ctl http://<服务端IP>:8081 -url ws://<服务端IP>:8080/ \
  -conns 50000 -clients 8 -client-procs 2 \
  -rates 10,20,50,100,200,400 -seconds 30 -confirm 1 -out l2.jsonl
./pulse-bench report l2.jsonl
```

`-remote "ssh -T <host> /path/pulse-bench"` 可以把客户端进程放到其他机器。每个模式加 `-h` 列出全部参数。

## 注意

- Cursor 等工具的沙箱会拒绝 Unix socket 的 `bind`，需要在沙箱外运行。
- `load` 构建会在内存里保存计时样本，RSS 只能在 `load` 构建之间比较；看每连接内存时用日志里的 `heapInuse` 和 `stack`。
- macOS 的内存压缩器会让 RSS 比堆加栈还小，所以 macOS 上 RSS 不可信。
