# BlazeWave Pulse documentation

English | [中文](zh/README.md)

Pulse is a WebSocket server framework built on [BlazeWave](https://github.com/heyehang/blazewave). It provides session management, a 16-byte binary protocol, and broadcast that shares one encoded frame across many connections.

The documentation is split into four categories by what the reader wants to do. Each page belongs to exactly one category:

| Directory | When to read it | Pages |
| --- | --- | --- |
| [start/](start/) | You are using Pulse for the first time | [Quick start](start/quickstart.md) |
| [how-to/](how-to/) | You have a specific task to do | [Broadcast and targeted send](how-to/broadcast.md), [Tune memory for connection scale](how-to/tune-for-scale.md), [Deploy on Ubuntu 24.04](how-to/deploy-linux.md), [Run load tests](how-to/run-load-tests.md) |
| [reference/](reference/) | You need to look up an exact fact | [API](reference/api.md), [Configuration](reference/config.md), [Wire protocol](reference/protocol.md), [Errors and stats](reference/errors-and-stats.md), [Load test environment variables](reference/load-test-env.md) |
| [understanding/](understanding/) | You want to know why it is designed this way | [Architecture and sequence](understanding/architecture.md), [Data structures](understanding/data-structures.md), [Performance characteristics](understanding/performance.md), [Design decisions](understanding/design-decisions.md) |

Other entry points:

- Load test methodology and results: [bench/](../bench/README.md)
- Changes: [CHANGES.md](../CHANGES.md)
- Documentation for the underlying transport library: [BlazeWave docs](https://github.com/heyehang/blazewave/tree/main/docs)
