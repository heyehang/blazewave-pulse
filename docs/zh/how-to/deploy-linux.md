# 在 Ubuntu 24.04 上部署

[English](../../how-to/deploy-linux.md) | 中文

本页给出单机承载约 20 万连接时的内核参数、systemd 服务和负载均衡配置。数值按本机实测推算，上线前请在目标机器上用 [运行压测](run-load-tests.md) 验证。

前提：TLS 在负载均衡终结，Pulse 只处理明文 ws。

## 机器规格

| 项目 | 最低 | 建议 |
| --- | --- | --- |
| CPU | 8 vCPU | 16 vCPU |
| 内存 | 16 GB | 32 GB |
| 网卡 | 支持多队列（RSS） | 多队列，中断分散到多个核 |

按每秒一次全量广播估算：本机每次投递 8–12 µs，约 1.6–2.3 核；云上 vCPU 是超线程，TCP 也比本机测试用的 Unix socket 贵，按 2 倍估约 4 核，最低配再留一倍余量。广播更频繁时按比例加 CPU，或者改成按标签分组发送。

## 第 1 步：内核参数

新建 `/etc/sysctl.d/90-pulse.conf`：

```conf
# 文件句柄：nr_open 必须不小于 systemd 的 LimitNOFILE
fs.file-max = 2097152
fs.nr_open = 2097152

# 监听队列：重启或发布后会有大批客户端同时重连
net.core.somaxconn = 65535
net.ipv4.tcp_max_syn_backlog = 65535
net.core.netdev_max_backlog = 16384

# TCP 内存，单位是 4 KiB 的页。以下按 32 GB 机器：最低 3 GB、压力 4 GB、上限 6 GB；16 GB 机器减半
net.ipv4.tcp_mem = 786432 1048576 1572864

# 单连接缓冲：消息小，初始值调低；上限保留，自动调整仍能涨上去
net.ipv4.tcp_rmem = 4096 16384 4194304
net.ipv4.tcp_wmem = 4096 16384 4194304
net.core.rmem_max = 4194304
net.core.wmem_max = 4194304

# 断开的连接尽快回收
net.ipv4.tcp_fin_timeout = 15
net.ipv4.tcp_max_orphans = 262144
net.ipv4.tcp_max_tw_buckets = 262144

# 长连接靠应用层心跳检测，keepalive 只作兜底
net.ipv4.tcp_keepalive_time = 600
net.ipv4.tcp_keepalive_intvl = 30
net.ipv4.tcp_keepalive_probes = 3

# 开了 ufw 或 iptables 时会加载 conntrack；默认表按内存算，可能只有 26 万
net.netfilter.nf_conntrack_max = 1048576
net.netfilter.nf_conntrack_buckets = 262144
net.netfilter.nf_conntrack_tcp_timeout_established = 1200
```

生效：

```sh
sudo sysctl --system
```

conntrack 的三行要在模块加载后才能写入。服务器不需要防火墙时，最好不加载 conntrack。

## 第 2 步：systemd 服务

新建 `/etc/systemd/system/pulse.service`：

```ini
[Unit]
Description=pulse websocket server
After=network-online.target

[Service]
ExecStart=/opt/pulse/pulse-server
# 24.04 的 systemd 默认软限制是 1024，必须显式设置，且不能超过 fs.nr_open
LimitNOFILE=1048576
# 阻塞系统调用会增加线程，避免被 TasksMax 卡住
TasksMax=infinity
# 32 GB 机器；16 GB 机器分别用 10G / 12G / 8GiB
MemoryHigh=20G
MemoryMax=24G
Environment=GOMEMLIMIT=16GiB
Environment=GOGC=200
Restart=on-failure
RestartSec=2s

[Install]
WantedBy=multi-user.target
```

Go 1.25 起会自动按 cgroup 的 CPU 配额设置 `GOMAXPROCS`，一般不用手动设置。

启动：

```sh
sudo systemctl daemon-reload
sudo systemctl enable --now pulse
```

## 第 3 步：Pulse 配置

```go
cfg := blazewavepulse.DefaultConfig()
cfg.ReadBufferSize = 2048           // 消息基本在 2 KiB 以内时
cfg.DiscardRequest = true           // 握手后不再需要 *http.Request 时
cfg.HeartbeatInterval = 25 * time.Second
```

每项的取舍见 [按连接规模调内存](tune-for-scale.md)。

## 第 4 步：负载均衡

如果你用七层负载均衡（nginx、Envoy 等）终结 TLS，它连后端时用的是自己的 IP 和临时端口。一个源 IP 连同一个后端 IP:端口最多约 6.4 万条连接，20 万连接一定会撞上这个上限。任选一种处理：

- 后端监听 4 个以上端口，全部加入上游；
- 负载均衡用多个源 IP，例如 nginx 的 `proxy_bind` 轮流绑定多个地址；
- 部署 4 个以上负载均衡节点。

四层透传、保留客户端 IP 的负载均衡没有这个问题。

负载均衡所在的机器也需要放宽端口范围、打开 `tcp_tw_reuse`、调高 fd 上限：

```conf
net.ipv4.ip_local_port_range = 1024 65535
net.ipv4.tcp_tw_reuse = 1
```

空闲超时（例如 nginx 的 `proxy_read_timeout`，默认 60 s）要大于心跳间隔，建议 120 s 以上。

## 第 5 步：重连风暴

发布或重启时，所有客户端会同时重连。客户端要用带随机抖动的指数退避。服务端按实测 1.7 万到 2 万条/s 的建连速率算，20 万连接全部重连约需 10–15 s。

## 验证

```sh
ss -s                              # 连接数
cat /proc/net/sockstat             # TCP 内存（mem 一列，单位是页）
systemctl show pulse -p MemoryCurrent
```

把 `pulse.Stats()` 的 `RingFull`、`WriteErrors`、`WriteStalled` 接入监控，持续增长说明有客户端读得慢或网络有问题。
