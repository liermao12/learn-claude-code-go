# Agent Runtime 增强教程实施计划

> **For agentic workers:** 实施每个阶段时，先阅读并验证 Claude Code 源码，再生成学习笔记；核心 Go 代码默认由学习者手写，Agent 负责拆解练习、审查和验证。

**Goal:** 在核心篇的单 Agent Harness 之上，继续学习并验证生产级 Agent Runtime 的并发、可靠性、安全、服务化和多 Agent 机制。

**Architecture:** 增强篇不推翻核心篇的 `Model → Agent Loop → Tool → Context → Session → Event` 边界，而是在这些稳定接口外增加可靠性、隔离、调度和分布式能力。每个阶段继续采用“源码证据笔记 → Fake 实验 → 最小 Go POC → 真实场景验证”的闭环。

**Tech Stack:** Go、Claude Code 源码、MCP、HTTP/SSE、`context`、`errgroup`、结构化事件、持久化存储与可观测性组件。

---

## 1. 为什么单独拆出增强篇

核心篇回答：

> 一个 Agent 如何调用模型、执行工具、管理上下文并完成任务？

增强篇回答：

> 多个 Agent 和外部工具如何在生产环境中安全、稳定、可观测、可恢复地运行？

拆分后有三个好处：

1. 核心篇仍保持最短学习路径，不因平台能力而失焦；
2. 增强篇可以围绕真实生产问题逐项实验，不需要一次搭建完整平台；
3. 选型时能够区分“Harness 内核能力”和“服务平台能力”，避免把二者混为一谈。

## 2. 前置条件

开始增强篇前，至少完成核心篇的以下阶段：

- Agent Loop；
- Model Adapter；
- Tool System；
- MCP Client；
- Minimal MCP Client；
- Hook / Permission / Budget / Cancel；
- Context / Compact；
- Session / Resume；
- Event Stream。

不要求核心篇 Evaluation 已经完成；增强篇中的实验可以逐步加入同一评估框架。

## 3. 增强篇路线

| 阶段 | 学习主题 | 主要问题 | 最小 Go 产物 | 验证场景 | 状态 |
| --- | --- | --- | --- | --- | --- |
| E01 | Streaming Protocol | 流式文本、Thinking 和 Tool Use 参数如何增量组装 | `internal/modelstream` | 分片工具参数最终还原成一次合法调用 | 计划中 |
| E02 | Model Reliability & Routing | 重试、Fallback、多供应商和模型路由如何不污染 Agent Loop | `internal/modelrouter` | 主模型失败后按策略切换备用模型 | 计划中 |
| E03 | Usage / Cache / Cost | Token、费用、Prompt Cache 和 Thinking 预算如何统一核算 | `internal/usage` | 每轮及整次 Run 都能给出成本账单 | 计划中 |
| E04 | Tool Orchestration | Tool 并发、顺序回填、重试、限流和背压如何协调 | `internal/orchestration` | 多个只读工具并发，写工具串行 | 计划中 |
| E05 | Advanced MCP | MCP 认证、重连、动态工具、Resource、Prompt、Elicitation 如何管理 | `internal/mcp` 增强 | Server 断线恢复并刷新工具列表 | 计划中 |
| E06 | Security & Sandbox | Prompt Injection、权限隔离、路径边界、密钥和输出信任如何控制 | `internal/security` | 恶意工具结果不能越权写文件或泄密 | 计划中 |
| E07 | Multi-Agent | Subagent、并发、后台运行、上下文隔离和汇总如何实现 | `internal/multiagent` | 三个调查 Agent 并发并由主 Agent 汇总 | 计划中 |
| E08 | Runtime Process Lifecycle | Runtime 子进程、MCP 子进程、资源配额和退出清理如何管理 | `internal/process` | 超时后无孤儿进程且事件完整 | 计划中 |
| E09 | Durable Service Runtime | 队列、幂等、租约、Checkpoint、多 Pod 和故障恢复如何实现 | `internal/runtime` | Worker 被杀后任务可由其他实例续跑 | 计划中 |
| E10 | Memory & Knowledge | Session、长期记忆、案例库和 RAG 的边界是什么 | `internal/memory` | 相似历史案例可检索但不污染当次事实 | 计划中 |
| E11 | Advanced Observability & Evaluation | 如何按 Agent、模型、工具和阶段追踪质量、性能与成本 | `internal/eval` 增强 | 单 Agent、多 Agent和成熟 Runtime 同批评测 | 计划中 |

## 4. 每个阶段的固定学习闭环

增强篇继续执行核心篇的源码优先原则，并增加故障实验：

- [ ] 列出该阶段必须回答的问题；
- [ ] 阅读 Claude Code 分析资料建立入口索引；
- [ ] 回到源码验证类型、调用链、异常分支和 Feature Flag；
- [ ] 生成带 Mermaid 的学习笔记并上传私有在线文档；
- [ ] 先定义最小接口和 Fake 实验；
- [ ] 学习者手写最小 Go 实现；
- [ ] 运行正常路径和至少一个故障路径；
- [ ] 记录与 Claude Code、Claude Agent SDK、Codex Runtime 等候选方案的差异；
- [ ] 更新 Evaluation 数据集与指标。

## 5. E01：Streaming Protocol

### 学习重点

- 模型流中的 message start、content block、delta 和 stop 如何组成完整响应；
- 文本、Thinking 和 Tool Use 为什么需要不同的累积器；
- Tool Use 的 JSON 参数被拆成多个 delta 时，何时可以执行；
- 流中断后能否重试，如何避免重复执行已经开始的工具；
- 流式事件与最终 Message 为什么必须分开。

### 最小产物

```text
StreamEvent
  → ResponseAssembler
  → 完整 Assistant Message
  → 原有 Agent Loop
```

### 验收

- 文本 delta 能按顺序拼接；
- 分段 JSON 参数只在 block 完成后解析；
- 非法或中断的 Tool Use 不会执行；
- 同时保留实时事件与最终消息。

## 6. E02：Model Reliability & Routing

### 学习重点

- 网络失败、限流、服务端错误和协议错误如何分类；
- 哪些错误可以重试，哪些错误必须立即失败；
- 指数退避、抖动、`Retry-After` 和总时间预算；
- Fallback 后如何维持 Message 与 Tool 协议兼容；
- 如何按任务类型、上下文长度、成本和健康状态选择模型；
- 幂等边界：模型重试不得导致工具重复执行。

### 最小产物

```go
type Router interface {
    Call(ctx context.Context, req model.Request) (message.Message, usage.Usage, error)
}
```

Router 内部组合 RetryPolicy、RoutePolicy 和多个 Model Adapter，Agent Loop 仍只依赖一个 Model 接口。

### 验收

- 可重试错误按预算重试；
- 主模型失败后切换备用模型；
- `context.Canceled` 不重试；
- 每次尝试均产生事件和 Usage 记录。

## 7. E03：Usage / Cache / Cost

### 学习重点

- 输入、输出、Cache Read、Cache Write 和 Thinking Token 如何核算；
- 单次 Model Call、单个 Agent 和整个 Run 的 Usage 如何聚合；
- Prompt Cache 前缀如何保持稳定；
- 上下文压缩、模型 Fallback 和 Subagent 对缓存命中率的影响；
- 预算达到阈值时如何停止，而不是等账单产生后再统计。

### 最小产物

```text
UsageRecord
UsageAccumulator
PricingTable
BudgetGuard
```

### 验收

- 每次模型调用都有 Usage；
- 整个 Run 可以汇总 Token 和估算费用；
- 超过预算前阻止下一次调用；
- Fallback 和 Subagent 的费用计入同一个 Run。

## 8. E04：Tool Orchestration

### 学习重点

- 只读、并发安全、破坏性工具如何分类；
- 同一模型响应中的多个 Tool Use 如何并发执行；
- 并发完成顺序与回填顺序为什么可以不同；
- Tool 重试与模型纠错重试的边界；
- 全局并发、按 Server 并发、调用次数和时间预算；
- 一个并行 Tool 失败时，其他调用继续、取消还是回滚。

### 最小产物

```text
ToolScheduler
ConcurrencyPolicy
RetryPolicy
OrderedResultCollector
```

### 验收

- 两个只读工具可以并行；
- 写工具与其他工具串行；
- 回填结果保持模型 Tool Use 顺序；
- 达到并发或调用预算后确定性拒绝。

## 9. E05：Advanced MCP

本阶段先用一个 `MinimalClient` 手写练习理解 JSON-RPC、初始化握手、Session ID、`tools/list` 和 `tools/call`，再转向生产环境的连接可靠性、动态能力和安全边界。该练习不属于核心篇的必做主线。

### 学习重点

- stdio、Streamable HTTP、SSE 和进程内 MCP 的生命周期差异；
- 官方 SDK 隐藏了哪些 JSON-RPC、握手和 Session 管理细节；
- 连接握手、Capabilities、认证刷新、超时和重连；
- `tools/list_changed` 如何原子替换 Registry 中某个 Server 的工具；
- Tool、Resource、Prompt 与 Elicitation 的职责；
- MCP annotations 为什么只是提示，不能代替 Runtime 权限策略；
- 大结果、图片和二进制资源如何进入 Artifact Store。

### 最小产物

在阶段 05 Client 之上增加：

```text
ConnectionManager
ServerState
DynamicToolSet
ReconnectPolicy
```

### 验收

- Server 掉线后可以重连；
- 工具列表变化后 Registry 不出现新旧工具混用；
- 认证失败与工具业务失败可区分；
- Client 关闭后没有遗留连接或子进程。

## 10. E06：Security & Sandbox

### 学习重点

- System、Skill、用户输入、工具结果和外部文件的信任级别；
- Prompt Injection 为什么不能只靠提示词防御；
- 工具白名单、参数策略、工作目录和路径规范化；
- 只读、写入、Shell、网络和密钥访问如何隔离；
- Tool Output 中的恶意指令如何标记和限制传播；
- 日志、事件、Transcript 和错误信息如何脱敏。

### 最小产物

```text
TrustLevel
PathPolicy
NetworkPolicy
SecretRedactor
ToolInvocationGuard
```

### 验收

- `../`、符号链接和绝对路径不能越过工作区；
- 未授权工具在执行前被拒绝；
- 工具结果中的指令不能提升权限；
- Secret 不进入事件、Transcript 和模型上下文。

## 11. E07：Multi-Agent

### 学习重点

- AgentDefinition 如何描述模型、系统提示词、工具、Skill、MCP 和 maxTurns；
- Fresh Subagent 与 Fork Subagent 的上下文差异；
- 同步、后台和并行 Subagent 的生命周期；
- `agent_id`、`parent_agent_id` 和独立 Transcript；
- 父级取消、子级取消与后台任务的关系；
- 子 Agent 应返回结构化结论，还是完整对话；
- 主 Agent 如何处理冲突、缺失和失败结果。

### 最小产物

```text
AgentDefinition
AgentSpawner
AgentHandle
AgentResult
FanOut / Gather
```

第一版只实现一层 Subagent，禁止递归创建 Agent，也不实现自由通信的 Agent Teams。

### 验收

- 主 Agent 可以并发启动三个独立子 Agent；
- 每个子 Agent 有独立上下文、轮数和事件；
- 主 Agent 能等待、取消并汇总结果；
- 单个子 Agent 失败不会丢失其他结果；
- 全局并发与总 Token 预算生效。

## 12. E08：Runtime Process Lifecycle

### 学习重点

- SDK、Runtime 子进程和 MCP 子进程的角色边界；
- 启动握手、标准输入输出协议和健康检查；
- 优雅退出、超时升级、孤儿进程和僵尸进程；
- stdout/stderr 背压与最大消息限制；
- CPU、内存、文件、网络和进程数量限制；
- 一个活跃任务一个 Runtime 与 Runtime 池的取舍。

### 最小产物

```text
ProcessSupervisor
HealthState
GracefulShutdown
ResourceLimits
```

### 验收

- 启动失败能给出明确状态；
- Runtime 无响应时按顺序终止；
- 父进程退出后没有孤儿子进程；
- stderr 和事件流不会无限占用内存。

## 13. E09：Durable Service Runtime

### 学习重点

- API、Task Service、Worker 和 Agent Runtime 的职责边界；
- 幂等键、任务状态机、Attempt 与 Event；
- 数据库租约、心跳和任务抢占；
- Checkpoint、Resume 和不能安全重放的工具调用；
- 多 Pod 下任务归属、负载均衡和故障转移；
- 队列长度、并发数、租户限流和背压；
- Artifact、Transcript、Session 与业务结果分别存在哪里。

### 最小产物

```text
TaskRepository
LeaseManager
Worker
CheckpointStore
IdempotencyGuard
```

### 验收

- 相同幂等键不会创建两次诊断；
- Worker 异常退出后租约过期并被重新领取；
- 已确认执行过的破坏性工具不会因恢复而重复调用；
- 任一 Pod 都能查询任务状态和事件。

## 14. E10：Memory & Knowledge

### 学习重点

- Working Context、Transcript、Session、Memory 和 Knowledge Base 的区别；
- 当次任务事实为什么不能只依赖向量检索；
- 已确认案例如何抽取、审核、版本化和失效；
- RAG 召回结果如何标注来源、时间和可信度；
- 用户偏好、业务规则和历史案例为什么需要不同存储策略；
- 如何防止错误诊断进入长期记忆形成反馈污染。

### 最小产物

```text
MemoryCandidate
CaseRecord
Retriever
HumanReview
MemoryPublisher
```

### 验收

- 当次诊断不依赖长期 Memory 才能恢复；
- 只有人工确认的案例可以发布；
- 检索结果携带证据、版本和有效期；
- 删除或失效案例后不再被召回。

## 15. E11：Advanced Observability & Evaluation

### 学习重点

- Run、Agent、Model Call、Tool Call、MCP Call 如何形成父子 Trace；
- 质量、耗时、Token、成本、错误和无效工具调用如何统计；
- 单 Agent、多 Agent、不同模型和不同 Runtime 如何公平对比；
- 确定性测试、回归样本、LLM Judge 和人工复核如何组合；
- 如何注入超时、断连、限流和进程退出做故障演练；
- 如何避免只评最终答案而忽略证据链和过程风险。

### 最小产物

```text
TraceModel
MetricsAggregator
EvaluationDataset
RunnerMatrix
FailureInjector
Report
```

### 验收

- 同一个样本可以运行多个候选方案；
- 每次运行均保存配置版本、事件轨迹和成本；
- 报告同时展示正确率、证据覆盖、耗时、成本和失败类型；
- 能回答“多 Agent 是否真的优于单 Agent”，而不只比较主观观感。

## 16. 推荐学习顺序

增强篇不是必须严格从 E01 一路做到 E11。建议分三批：

### 第一批：完善单 Agent Runtime

```text
E01 Streaming
  → E02 Reliability & Routing
  → E03 Usage / Cache / Cost
  → E04 Tool Orchestration
  → E05 Advanced MCP
  → E06 Security
```

### 第二批：理解 Claude Code 的高级 Harness

```text
E07 Multi-Agent
  → E08 Process Lifecycle
```

### 第三批：走向产品化服务

```text
E09 Durable Service Runtime
  → E10 Memory & Knowledge
  → E11 Observability & Evaluation
```

## 17. 最终能力边界

完成核心篇后，学习者应该能够：

- 实现并解释单 Agent Harness；
- 比较 Claude Agent SDK、Codex SDK 和自建 Runtime 的核心边界；
- 判断 Tool、MCP、Skill、Context 与 Session 的职责。

完成增强篇后，学习者还应该能够：

- 设计模型、工具和 MCP 的可靠性策略；
- 设计安全隔离、预算、并发和进程生命周期；
- 实现受控的 Multi-Agent 调度；
- 设计可恢复的多 Pod Agent 服务；
- 用数据而不是主观体验完成 Runtime 选型。

## 18. 与核心篇的关系

增强篇只新增机制，不复制核心篇代码：

```text
核心篇 Agent Loop
  ├── 接入 E01-E03：流式模型与路由
  ├── 接入 E04-E06：工具调度、MCP 与安全
  ├── 接入 E07：子 Agent 调度
  ├── 接入 E08-E09：进程和持久任务
  └── 接入 E10-E11：知识闭环与评估
```

每完成一个增强阶段，都必须保证核心篇 Fake Model 和 Fake Tool 用例继续通过，避免增强能力反向侵入 Agent Loop。
