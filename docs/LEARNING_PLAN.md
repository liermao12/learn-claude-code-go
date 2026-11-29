# Claude Code Harness 学习与 Go 实现计划

## 1. 目标

本项目不是逐行翻译 Claude Code，也不追求做一个新的终端产品。目标是：

1. 从源码中理解生产级 Agent Harness 的核心职责、边界和权衡。
2. 用最少的 Go 代码分别验证这些机制。
3. 使用交易工单诊断场景检验哪些设计值得复用，哪些能力可以延后。
4. 最终形成可用于 Agent Runtime 选型和自建决策的代码、笔记和实验数据。

## 2. 资料与证据优先级

结论按以下优先级获取：

1. Claude Code 源码：事实来源。
2. `claude-code-analysis`：用于快速定位和提出问题，结论仍需回源码确认。
3. 本项目实验：用于验证 Go 实现和场景适配性。
4. 个人推断：必须明确标记，不能写成源码事实。

笔记使用以下标签：

- `[CODE]`：可由源码直接确认。
- `[ANALYSIS]`：来自分析资料，并已找到对应源码入口。
- `[INFERENCE]`：根据源码行为做出的设计推断。
- `[POC]`：由本项目可复现实验验证。

源码引用统一写成 `<claude-code-root>/src/...`，不在文档中记录个人机器绝对路径。

## 3. 固定学习闭环

每个模块都按下面的顺序推进：

1. **列问题**：明确这次要回答什么，不漫无目的浏览源码。
2. **读分析资料**：建立目录和关键词索引。
3. **回源码验证**：记录入口、关键类型、主调用链和异常分支。
4. **画链路图**：说明参与角色及调用顺序。
5. **提炼设计原则**：区分机制、策略和产品 UI。
6. **定义最小 Go 范围**：明确本阶段实现与暂不实现的能力。
7. **先写验证用例**：默认使用 Fake Model 和 Fake Tool，避免模型不确定性干扰机制验证。
8. **学习者手写并复盘**：Codex 默认不代写核心实现，只负责答疑、代码审查和解释测试问题。
9. **上传在线文档**：调用 `upload_markdown` 创建私有在线文档；同一阶段后续修改必须复用原 `hashId` 更新。

一个模块只有同时具备“源码证据笔记、链路图、最小实现、可复现验证、在线文档链接”才算完成。

## 4. 模块路线

| 阶段 | 学习主题 | 主要问题 | 最小 Go 产物 | 验证场景 | 状态 |
| --- | --- | --- | --- | --- | --- |
| 00 | 架构总览 | Harness 有哪些角色，边界在哪里 | 目录骨架和术语表 | 能解释一次请求的完整路径 | 已完成 |
| 01 | Message / Event Model | 模型消息、工具调用和运行事件如何区分 | `internal/message`、`internal/event` | Message 与 Event 结构可编译 | 已完成（最小版） |
| 02 | Agent Loop | 模型、工具和终止条件如何构成循环 | `internal/agent` | Fake Model 调用工具后给出最终答案 | 已完成 |
| 03 | Model Adapter | 如何隔离模型厂商协议 | `internal/model` | Fake 与 HTTP Adapter 可替换 | 已完成 |
| 04 | Tool System | 工具注册、校验、执行、结果回填如何统一 | `internal/tool` | 正常、参数错误、执行失败 | 源码学习完成，等待手写 |
| 05 | MCP Client | MCP 工具如何发现并映射成统一 Tool | `internal/mcp` | 连接测试 MCP 并执行工具 | 计划中 |
| 06 | Hook / Permission / Budget / Cancel | 生命周期 Hook、执行前拦截、预算和取消如何生效 | `internal/policy` | Hook、白名单、次数上限、超时、取消 | 计划中 |
| 07 | Artifact Store | 超大工具结果怎样落盘和按需读取 | `internal/artifact` | 大日志不直接撑爆上下文 | 计划中 |
| 08 | Context / Compact | 工作上下文如何组装、裁剪和压缩 | `internal/context` | 压缩后仍保留关键证据 | 计划中 |
| 09 | Session / Resume | 完整轨迹如何持久化和恢复 | `internal/session` | 进程重启后继续同一会话 | 计划中 |
| 10 | Skill Loading | Skill 如何按需发现、加载和注入 | `internal/skill` | 先展示目录，命中后加载正文 | 计划中 |
| 11 | Event Stream | 运行轨迹如何实时输出和持久化 | SSE / Event Store | 前端实时看到模型与工具事件 | 计划中 |
| 12 | Evaluation | 如何比较 Claude 版与 Go 版的质量 | `internal/eval` | 同一批工单对比成功率、耗时和成本 | 计划中 |

## 5. 实现原则

- 先实现机制，再接真实模型和真实 MCP。
- 核心学习代码默认由学习者手写；Codex 提供源码笔记、练习拆解、测试和代码审查。
- 一个阶段只引入一个主要复杂度。
- 核心循环不依赖 CLI、Web UI 或数据库。
- 模型消息、运行事件、持久化记录使用不同类型，不用一个大结构包揽所有职责。
- 先保证确定性测试，再进行真实工单实验。
- 不复制与学习目标无关的 Claude Code 产品功能，例如终端渲染、远程控制、插件市场和多 Agent 协作。

## 6. 面向交易工单的最终验收

完成核心阶段后，使用固定工单样本集同时运行现有 Claude 方案和 Go POC，至少记录：

- 是否得到完整结论；
- 关键证据覆盖率；
- 工具调用成功率与无效调用数；
- 总耗时、模型调用次数与 Token；
- 是否触发上下文压缩，以及压缩后是否遗漏关键证据；
- 人工复核结果。

这些数据用于回答“复用成熟 Runtime 还是继续自建”，而不是只比较代码量。

## 7. 在线文档登记

每个阶段只维护一篇在线文档，默认 `private`。修改本地笔记后，先读取线上最新版本，再使用相同 `hashId` 整篇更新，避免产生重复文档。

| 阶段 | 文档 | hashId | 在线链接 |
| --- | --- | --- | --- |
| 00 | Claude Code Agent Harness 架构总览 | `4af445325b6207c373c4b056e23a696a` | [查看](https://markdown.inshopline.com/docs/4af445325b6207c373c4b056e23a696a) |
| 01 | Message / Event Model | `2fedd54d696f8d9cbe49774c31b66135` | [查看](https://markdown.inshopline.com/docs/2fedd54d696f8d9cbe49774c31b66135) |
| 02 | Agent Loop | `546c3fc8dda05a239ee6d7335e257e20` | [查看](https://markdown.inshopline.com/docs/546c3fc8dda05a239ee6d7335e257e20) |
| 03 | Model Adapter | `57de4732d026c638bc2e5b333645ac33` | [查看](https://markdown.inshopline.com/docs/57de4732d026c638bc2e5b333645ac33) |
| 04 | Tool System | `b2c71cffd8ad3d33f09037645c192b1f` | [查看](https://markdown.inshopline.com/docs/b2c71cffd8ad3d33f09037645c192b1f) |
