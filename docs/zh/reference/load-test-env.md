# 压测环境变量

[English](../../reference/load-test-env.md) | 中文

`load` tag 下的测试从环境变量读规模和时长。命令示例见 [运行压测](../how-to/run-load-tests.md)。

服务端固定 `GOMAXPROCS=4`；客户端共 4 核，由 `LOAD_CLIENTS` 个子进程平分。

## 通用

| 变量 | 默认 | 说明 |
| --- | --- | --- |
| `LOAD_NET` | TCP | 设为 `unix` 时服务端和客户端走 Unix socket，绕开本机回环 TCP 的内核上限 |
| `LOAD_CLIENTS` | 1 | 客户端子进程数 K，每个进程 `GOMAXPROCS = 4 / K` |
| `LOAD_DIAL_CONCURRENCY` | 64 | 每个客户端进程的并发拨号数 |
| `LOAD_CLIENT_TIMEOUT` | 90 s | 客户端进程的总超时 |
| `LOAD_HEARTBEAT` | 0（关闭） | 服务端心跳间隔 |
| `LOAD_READ_BUFFER` | 0（用默认 4096） | 服务端 `ReadBufferSize` |
| `LOAD_DISCARD_REQUEST` | 空 | 设为 `1` 时服务端 `DiscardRequest = true` |
| `LOAD_TARGET_HOSTS` | 空 | 逗号分隔的服务端地址；第 i 个客户端进程连第 i 个地址（取模），服务端监听 `0.0.0.0` |
| `LOAD_LISTEN_HOST` | `127.0.0.1` | 服务端监听地址（未设 `LOAD_TARGET_HOSTS` 时） |
| `LOAD_BIND_HOST` | 空 | 客户端拨号时绑定的源地址 |
| `LOAD_HEAPPROFILE` | 空 | 在所有客户端还连着时，把服务端堆 profile 写到这个路径 |
| `LOAD_CLIENT_CPUPROFILE` | 空 | 客户端 CPU profile 路径前缀，文件名后加进程号 |

## `TestBaselineRamp`：找拐点

| 变量 | 默认 | 说明 |
| --- | --- | --- |
| `LOAD_RAMP_CONNS` | `256,1024,4096` | 连接数档位 |
| `LOAD_RAMP_RATES` | `20,50,100,150,200,300,400,500,600,800` | 每秒广播次数档位 |
| `LOAD_RAMP_PAYLOAD` | 64 | 载荷字节数 |
| `LOAD_RAMP_SECONDS` | 5 | 每档时长 |
| `LOAD_SLO_P99` | 50 ms | 到达 p99 的目标。大连接数时一次扇出就要上百毫秒，应按连接数放宽 |

拐点原因按下表顺序判断，第一条命中的就是结果。“预算”指服务端 4 核，即 400%。命中后会原样复跑一次，两次都命中才算拐点。

| 原因 | 判定 |
| --- | --- |
| `loss` | 有消息没送达 |
| `server_behind` | 排空 p90 超过广播间隔，且排空 p50 超过半个间隔或到达 p99 超过 SLO；服务端 CPU 不低于 200% |
| `io_bound` | 同上，但服务端 CPU 低于 200%：在等内核或传输层，不是服务端代码慢 |
| `cpu_saturated` | 服务端 CPU 超过 360% |
| `client_bound` | 到达 p99 超过 SLO，但服务端写出 p99 不到 SLO 的四分之一、CPU 低于 200%：客户端收不过来，是压测装置的上限 |
| `slo` | 到达 p99 超过 SLO |

## `TestLoadScale`：连接规模

| 变量 | 默认 | 说明 |
| --- | --- | --- |
| `LOAD_SCALE_CONNS` | `10000` | 连接数档位，逗号分隔 |
| `LOAD_SCALE_ROUNDS` | 3 | 连上后广播几轮，每轮等出站排空 |

## `TestBaselineSoak`：长稳

| 变量 | 默认 | 说明 |
| --- | --- | --- |
| `LOAD_SOAK_CONNS` | 1024 | 连接数 |
| `LOAD_SOAK_RATE` | 20 | 每秒广播次数 |
| `LOAD_SOAK_PAYLOAD` | 64 | 载荷字节数 |
| `LOAD_SOAK` | 1 min | 总时长 |
| `LOAD_SOAK_WINDOW` | 10 s | 采样窗口 |
| `LOAD_SOAK_SAMPLE_EVERY` | 100 | 客户端每多少条消息记一次到达延迟 |

## `TestBaselineChurn`：连接变动

| 变量 | 默认 | 说明 |
| --- | --- | --- |
| `LOAD_CHURN_STEADY` | 1024 | 常驻连接数 |
| `LOAD_CHURN_BROADCAST_RATE` | 20 | 对常驻连接每秒广播次数 |
| `LOAD_CHURN_RATE` | 200 | 每秒新建的变动连接数，一半正常关闭、一半直接断开 |
| `LOAD_CHURN_HOLD` | 500 ms | 变动连接保持多久 |
| `LOAD_CHURN_SECONDS` | 20 | 变动持续时长 |
| `LOAD_CHURN_TAIL_SECONDS` | 5 | 变动结束后继续观察的时长 |

## 内部使用

`LOAD_URL`、`LOAD_N`、`LOAD_EXPECT`、`LOAD_SLOW`、`LOAD_SAMPLE_EVERY`、`LOAD_UNIX_PATH`、`PULSE_LOAD_CLIENT`、`PULSE_LOAD_CHURN` 由测试进程传给客户端子进程，不需要手动设置。
