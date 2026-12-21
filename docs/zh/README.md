# BlazeWave Pulse 文档

[English](../README.md) | 中文

Pulse 是基于 [BlazeWave](https://github.com/heyehang/blazewave) 的 WebSocket 服务端框架：会话管理、16 字节二进制协议，以及把同一份编码帧共享给大量连接的广播。

文档按读者要做的事分成四类，每页只属于一类：

| 目录 | 什么时候看 | 页面 |
| --- | --- | --- |
| [start/](../start/) | 第一次用 Pulse | [快速上手](start/quickstart.md) |
| [how-to/](../how-to/) | 有一件具体的事要做 | [广播与定向发送](how-to/broadcast.md)、[按连接规模调内存](how-to/tune-for-scale.md)、[在 Ubuntu 24.04 上部署](how-to/deploy-linux.md)、[运行压测](how-to/run-load-tests.md) |
| [reference/](../reference/) | 查一个确切的事实 | [API](reference/api.md)、[配置](reference/config.md)、[线上协议](reference/protocol.md)、[错误与统计](reference/errors-and-stats.md)、[压测环境变量](reference/load-test-env.md) |
| [understanding/](../understanding/) | 想知道为什么这样设计 | [架构与时序](understanding/architecture.md)、[数据结构](understanding/data-structures.md)、[性能特性](understanding/performance.md)、[设计取舍](understanding/design-decisions.md) |

其他入口：

- 压测方法和结果：[bench/](../../bench/zh/README.md)
- 版本变化：[CHANGES.md](../../CHANGES_zh.md)
- 底层传输库的文档：[BlazeWave docs](https://github.com/heyehang/blazewave/tree/main/docs)
