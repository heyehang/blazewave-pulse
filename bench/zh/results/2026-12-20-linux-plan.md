# 2026-12-20：Linux 服务器测试计划

[English](../../results/2026-12-20-linux-plan.md) | 中文

> 状态：待执行。还没有在 Linux 物理机上用 TCP 测过。

## 为什么需要 Linux 服务器

macOS 上能测的都已测完，剩下的问题都卡在 macOS 本身：

1. **本机 TCP 吞吐卡在内核**。lo0 只有一个内核线程负责投递，拐点在 20.5–41 万次/s 之间，加虚拟网卡也没用。Linux 的回环在发送方所在 CPU 上做软中断，同机 TCP 就能测到组件本身。
2. **本机 TCP 连接规模受限**。每个源地址只有 16,384 个临时端口。Linux 可以把端口范围放宽到 1024–65535，而且整个 127.0.0.0/8 都是本机地址，多个目标地址各有一套端口。
3. **和主流框架对比**必须在同一台 Linux 机器上用同一套用例。

## 机器要求

| 项目 | 最低 | 建议 | 说明 |
| --- | --- | --- | --- |
| 系统 | Ubuntu 24.04 | Ubuntu 24.04，内核 6.8 | 物理机最好；虚拟机要独占 vCPU |
| CPU | 8 核 | 16 核以上 | 服务端和客户端用 `taskset` 分开绑核 |
| 内存 | 16 GB | 64 GB | 服务端每连接约 15 KiB Go 堆加栈，另加内核 3–5 KiB；同机客户端也要差不多：20 万连接两边合计约 10 GB，100 万连接约 50 GB |
| 第二台机器 | 不需要 | 有更好 | 可以测真实网卡 |

服务器上不需要装 Go：本地交叉编译 `go test -tags load -c` 的测试二进制和 `cmd/pulse-bench`，复制上去即可。

## 准备

1. 记录环境：`lscpu`、`free -g`、`uname -r`、`lsmod | grep conntrack`、`ufw status`、`nproc`、NUMA 拓扑。
2. `sudo sh server-tune.sh apply` 调内核参数（[server-tune.sh](../../server-tune.sh)，只在运行时修改，`revert` 恢复），`status` 核对。
3. 冒烟：1024 连接 × 20/s 跑 5 s，确认全部送达。

## 测试矩阵

核数按 16 核服务器举例：服务端 8 核、客户端 8 核。

### A. 同机 TCP 拐点

- 连接数 1024、4096、1 万；速率 100、200、400、600、800、1200/s；每档 10 s。
- 服务端 `GOMAXPROCS` 取 2、4、8，得到每核吞吐和扩展性。
- 同时采集 `mpstat -P ALL 1`（看软中断落在哪些核上）、`pidstat -u -p <server> 1`、`ss -s`。
- 对照组：同机 `LOAD_NET=unix` 再跑一遍。
- 完成条件：每个连接档都有拐点，且原因是服务端 CPU，不是内核或客户端。

### B. 连接规模

- 1 万、5 万、10 万、20 万连接；内存够的话再测 50 万、100 万。
- 先跑 `TestLoadScale`，再在每档跑 10/s、50/s、100/s 各 30 s 找拐点。
- 客户端分散到 127.0.0.1–127.0.0.8：`pulse-bench run -url` 传多个地址，或设置 `LOAD_TARGET_HOSTS`。
- 完成条件：每档 100% 送达；10 万连接时给出 RSS、每连接字节数、建连速率和拐点。

### C. 长稳与连接变动

- 长稳：1 万连接，A 测出拐点的 50%，30 分钟，重复 3 次。
- 连接变动：1 万常驻，每秒 500 次建连和断连，10 分钟。
- 完成条件：全部 100% 送达；RSS、goroutine、fd 没有持续增长；结束后回到起点。

### D. BlazeWave 单独基准

- `TestLoadEcho`、`TestLoadTransport`、`TestLoadScale`（BlazeWave 仓库，`load` tag）。
- 补握手速率和空闲连接内存（1 万、10 万条空闲连接）。

### E. 与主流框架对比

- 工具：[lesismal/go-websocket-benchmark](https://github.com/lesismal/go-websocket-benchmark)，已接好 gorilla、gws、nbio、gobwas、fasthttp。需要为 BlazeWave 写一个服务端适配。
- 用同一份配置跑全部框架：1 万连接 × 1 KiB 回显、速率测试、10 万连接回显。每个框架 3 次取中位数。
- 补一个广播扇出场景：为 gws、gorilla 各写一个最简单的全量广播服务端，和 Pulse 比投递吞吐和到达 p99。

## 验收标准（初稿）

| 维度 | 标准 |
| --- | --- |
| 正确性 | 所有档位 100% 送达，写错误为 0；30 分钟长稳 3 次没有漂移 |
| 吞吐 | 服务端 8 核、1 万连接、64 B 广播、到达 p99 ≤ 50 ms 时，投递不低于 100 万次/s |
| 规模 | 10 万连接 100% 送达，每连接 RSS ≤ 40 KiB，建连 ≥ 5,000 条/s |
| 对比 | 回显 TPS 在 gorilla、gws 的 ±10% 以内；每连接内存不高于 gws |

测完执行 `sudo sh server-tune.sh revert` 恢复内核参数。
