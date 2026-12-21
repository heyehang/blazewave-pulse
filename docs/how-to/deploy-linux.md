# Deploy on Ubuntu 24.04

English | [中文](../zh/how-to/deploy-linux.md)

This page gives the kernel parameters, systemd service, and load balancer configuration for a single machine handling about 200k connections. The values are extrapolated from local measurements; before going live, verify them on the target machine with [Run load tests](run-load-tests.md).

Assumption: TLS terminates at the load balancer, and Pulse handles only plaintext ws.

## Machine specs

| Item | Minimum | Recommended |
| --- | --- | --- |
| CPU | 8 vCPU | 16 vCPU |
| Memory | 16 GB | 32 GB |
| NIC | Multi-queue support (RSS) | Multi-queue, with interrupts spread across multiple cores |

Estimate based on one full broadcast per second: locally each delivery costs 8–12 µs, about 1.6–2.3 cores. Cloud vCPUs are hyperthreads, and TCP is also more expensive than the Unix socket used in local tests, so estimate 2× for about 4 cores, then leave another 2× headroom for the minimum spec. When broadcasting more often, add CPU proportionally, or switch to sending by tag groups.

## Step 1: Kernel parameters

Create `/etc/sysctl.d/90-pulse.conf`:

```conf
# File handles: nr_open must be no smaller than systemd's LimitNOFILE
fs.file-max = 2097152
fs.nr_open = 2097152

# Listen queue: after a restart or release, many clients reconnect at the same time
net.core.somaxconn = 65535
net.ipv4.tcp_max_syn_backlog = 65535
net.core.netdev_max_backlog = 16384

# TCP memory, in 4 KiB pages. The values below are for a 32 GB machine: minimum 3 GB, pressure 4 GB, maximum 6 GB; halve them for a 16 GB machine
net.ipv4.tcp_mem = 786432 1048576 1572864

# Per-connection buffers: messages are small, so lower the initial value; keep the maximum so autotuning can still grow it
net.ipv4.tcp_rmem = 4096 16384 4194304
net.ipv4.tcp_wmem = 4096 16384 4194304
net.core.rmem_max = 4194304
net.core.wmem_max = 4194304

# Reclaim closed connections quickly
net.ipv4.tcp_fin_timeout = 15
net.ipv4.tcp_max_orphans = 262144
net.ipv4.tcp_max_tw_buckets = 262144

# Long-lived connections rely on application-level heartbeats; keepalive is only a fallback
net.ipv4.tcp_keepalive_time = 600
net.ipv4.tcp_keepalive_intvl = 30
net.ipv4.tcp_keepalive_probes = 3

# conntrack is loaded when ufw or iptables is enabled; the default table is sized by memory and may hold only 260k
net.netfilter.nf_conntrack_max = 1048576
net.netfilter.nf_conntrack_buckets = 262144
net.netfilter.nf_conntrack_tcp_timeout_established = 1200
```

Apply:

```sh
sudo sysctl --system
```

The three conntrack lines can only be written after the module is loaded. If the server does not need a firewall, it is best not to load conntrack.

## Step 2: systemd service

Create `/etc/systemd/system/pulse.service`:

```ini
[Unit]
Description=pulse websocket server
After=network-online.target

[Service]
ExecStart=/opt/pulse/pulse-server
# The default soft limit of systemd on 24.04 is 1024; it must be set explicitly and must not exceed fs.nr_open
LimitNOFILE=1048576
# Blocking system calls add threads; avoid being capped by TasksMax
TasksMax=infinity
# 32 GB machine; for a 16 GB machine use 10G / 12G / 8GiB respectively
MemoryHigh=20G
MemoryMax=24G
Environment=GOMEMLIMIT=16GiB
Environment=GOGC=200
Restart=on-failure
RestartSec=2s

[Install]
WantedBy=multi-user.target
```

Since Go 1.25, `GOMAXPROCS` is set automatically from the cgroup CPU quota, so you usually do not need to set it manually.

Start:

```sh
sudo systemctl daemon-reload
sudo systemctl enable --now pulse
```

## Step 3: Pulse configuration

```go
cfg := blazewavepulse.DefaultConfig()
cfg.ReadBufferSize = 2048           // when messages are mostly within 2 KiB
cfg.DiscardRequest = true           // when *http.Request is no longer needed after the handshake
cfg.HeartbeatInterval = 25 * time.Second
```

For the trade-offs of each option, see [Tune memory for connection scale](tune-for-scale.md).

## Step 4: Load balancer

If you use a layer-7 load balancer (nginx, Envoy, etc.) to terminate TLS, it connects to the backend with its own IP and ephemeral ports. One source IP can open at most about 64k connections to the same backend IP:port, so 200k connections will definitely hit this limit. Pick any one of these fixes:

- Have the backend listen on 4 or more ports, and add all of them to the upstream;
- Have the load balancer use multiple source IPs, for example nginx `proxy_bind` rotating across several addresses;
- Deploy 4 or more load balancer nodes.

A layer-4 pass-through load balancer that preserves client IPs does not have this problem.

The machine running the load balancer also needs a wider port range, `tcp_tw_reuse` enabled, and a higher fd limit:

```conf
net.ipv4.ip_local_port_range = 1024 65535
net.ipv4.tcp_tw_reuse = 1
```

The idle timeout (for example nginx `proxy_read_timeout`, default 60 s) must be larger than the heartbeat interval; 120 s or more is recommended.

## Step 5: Reconnect storms

During a release or restart, all clients reconnect at the same time. Clients must use exponential backoff with random jitter. At the measured server connection rate of 17k to 20k connections/s, reconnecting all 200k connections takes about 10–15 s.

## Verification

```sh
ss -s                              # connection count
cat /proc/net/sockstat             # TCP memory (mem column, in pages)
systemctl show pulse -p MemoryCurrent
```

Feed `RingFull`, `WriteErrors`, and `WriteStalled` from `pulse.Stats()` into monitoring. Continuous growth means some clients read slowly or there is a network problem.
