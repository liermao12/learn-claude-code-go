# learn-claude-code-go

使用 Go 逐步复现 Claude Code Agent Harness 的核心机制，用于学习 Agent Loop、工具调用、权限控制、上下文管理、会话持久化和事件流。

## 当前阶段

项目已完成最小 Go 环境初始化。每个模块都遵循同一流程：Codex 阅读并讲解源码、形成学习笔记和验收测试，再由学习者手写最小 Go 版本，最后共同复盘。

学习入口：

- [学习与实现计划](docs/LEARNING_PLAN.md)
- [Claude Code 架构总览](docs/00-architecture-overview.md)（[在线版](https://markdown.inshopline.com/docs/4af445325b6207c373c4b056e23a696a)）
- [统一术语表](docs/TERMS.md)
- [阶段 01：Message / Event Model](docs/notes/01-message-and-event-model.md)（[在线版](https://markdown.inshopline.com/docs/2fedd54d696f8d9cbe49774c31b66135)）
- [阶段 02：Agent Loop](docs/notes/02-agent-loop.md)（[在线版](https://markdown.inshopline.com/docs/546c3fc8dda05a239ee6d7335e257e20)）
- [阶段 03：Model Adapter](docs/notes/03-model-adapter.md)（[在线版](https://markdown.inshopline.com/docs/57de4732d026c638bc2e5b333645ac33)）
- [模块学习笔记模板](docs/notes/TEMPLATE.md)

## 运行

```bash
go run ./cmd/agent
```

阶段 01、02 已完成。阶段 03 的源码学习笔记已经准备好，等待学习者手写最小 Model Adapter。

