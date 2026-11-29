# 02：Agent Loop

> 状态：已完成（源码学习、最小 Go POC 与运行轨迹均已验证）  
> 对应 Go 包：`internal/agent`  
> 证据范围：Claude Code 客户端 Harness 的 `query.ts`、`query/deps.ts`、`toolOrchestration.ts`；缺失的内部类型文件不做猜测。  
> 在线文档：https://markdown.inshopline.com/docs/546c3fc8dda05a239ee6d7335e257e20

## 1. 学习目标

本阶段只回答 Agent Runtime 最核心的问题：

1. 模型返回最终文本和返回 Tool Call 时，Runtime 分别做什么？
2. Tool Result 为什么必须重新放回消息历史？
3. Runtime 如何决定继续下一轮或结束？
4. 怎样用 Fake Model 和 Fake Tool 跑通一次完整循环？

本阶段不实现真实模型 API、MCP、工具注册、权限、上下文压缩、会话持久化和并发工具调用。

## 2. 一句话结论

Agent Loop 本质上是一个由 Runtime 驱动的状态循环：模型只决定“回答还是调用工具”，Runtime 负责调用模型、执行工具、保存消息、回填结果，并用轮数、取消和错误等确定性规则控制循环终止。

## 3. Claude Code 中的位置

Claude Code 的主链路可以压缩为：

```text
QueryEngine.submitMessage()
  -> query(params)
    -> queryLoop(params)
      -> while (true)
        -> callModel(messages, tools)
        -> 收集 assistant message 与 tool_use
        -> 无 tool_use：return completed
        -> 有 tool_use：runTools(...)
        -> 收集 tool_result
        -> messages = history + assistant + tool results
        -> 检查 maxTurns
        -> 下一轮
```

`QueryEngine` 负责一次会话中的消息状态、Transcript 和 SDK 输出；`queryLoop` 负责一轮内部的模型—工具循环。本阶段只学习后者。

## 4. 主执行流程

```mermaid
flowchart TD
    START[接收用户 Message] --> INIT[初始化 messages / turn / runID]
    INIT --> MODEL[调用 Model]
    MODEL --> ASSISTANT[得到 Assistant Message]
    ASSISTANT --> CHECK{包含 tool_use?}

    CHECK -- 否 --> COMPLETE[输出 run.completed]
    COMPLETE --> RETURN[返回最终 Assistant Message]

    CHECK -- 是 --> TOOL[逐个执行 Tool Call]
    TOOL --> RESULT[生成 tool_result ContentBlock]
    RESULT --> APPEND[把 Assistant 与 Tool Result 加入 messages]
    APPEND --> LIMIT{达到 MaxTurns?}
    LIMIT -- 否 --> MODEL
    LIMIT -- 是 --> FAILED[输出 run.failed]
    FAILED --> ERROR[返回 MaxTurns 错误]

    MODEL -. 调用失败 .-> FAILED
    TOOL -. 执行失败 .-> TOOL_ERROR[生成失败 Tool Result 或终止]
    TOOL_ERROR --> APPEND
```

## 5. 一次工单诊断 POC 的消息变化

### 初始状态

```text
messages = [
  user: "排查 TICKET-26614"
]
```

### 第一次调用模型

Fake Model 返回：

```text
assistant:
  text: "我先读取工单"
  tool_use:
    id: call-1
    name: jira.get_issue
    input: {"issue_key":"TICKET-26614"}
```

### Runtime 执行 Fake Tool

Runtime 生成：

```text
user:
  tool_result:
    tool_use_id: call-1
    output: "工单描述：批量发货提示失败"
```

### 第二次调用模型

此时模型收到完整历史：

```text
user 初始问题
assistant 的 text + tool_use
user 的 tool_result
```

Fake Model 看到 Tool Result 后返回最终文本，不再请求工具，循环结束。

## 6. 循环中的角色

| 角色 | 最小职责 | 本阶段实现方式 |
| --- | --- | --- |
| Runner | 保存消息、驱动循环、检查终止条件 | 学习者手写 |
| Model | 根据 Message 历史返回 Assistant Message | Fake Model |
| Tool Executor | 接收一个 `tool_use` 并返回 `tool_result` | Fake Tool |
| Event Handler | 接收 `run.*`、`model.*`、`tool.*` 事件 | 先打印到控制台 |
| Message History | 下一轮调用模型所需的工作上下文 | 内存切片 |

接口应该由 `internal/agent` 这个消费方定义，只暴露 Agent Loop 真正需要的方法。真实模型和真实工具在后续阶段实现这些接口。

## 7. Runtime 状态

最小 Runner 只需要维护：

- `messages`：当前完整工作消息；
- `turn`：已经调用模型的轮数；
- `maxTurns`：硬上限；
- `runID`：事件关联标识；
- `sequence`：事件顺序；
- Model、Tool Executor 和 Event Handler 三个依赖。

Claude Code 的真实 `State` 还包含 Compact、输出 Token 恢复、Stop Hook、Tool Summary 等状态。本阶段全部延后。

## 8. 继续与终止条件

### 继续下一轮

当前 Assistant Message 至少包含一个 `tool_use`，并且：

- 工具结果已经生成；
- 没有被取消；
- 下一轮没有超过 `maxTurns`。

### 正常完成

Assistant Message 不包含 `tool_use`，说明模型已经给出最终答案。

### 异常终止

最小版本只保留：

- Model 返回错误；
- Tool Executor 返回无法转成 Tool Result 的错误；
- `context.Context` 被取消；
- 超过 `maxTurns`。

真实 Claude Code 还会处理 prompt too long、max output tokens、fallback model、Stop Hook、Token Budget 和 Compact 恢复，本阶段不复制。

## 9. Tool 失败应该怎样处理

生产级 Agent 中，普通工具失败最好转成 `tool_result` 且 `is_error=true`，再交给模型决定换查询条件、换工具或报告限制；只有 Runtime 自身无法继续时才直接终止。

为了最快跑通，本阶段 Fake Tool 只实现成功路径。失败语义留到工具系统阶段补充，但 Runner 的结构不要假设工具永远成功。

## 10. 源码证据

| 结论 | 证据文件 | 符号或位置 | 等级 | 备注 |
| --- | --- | --- | --- | --- |
| `query()` 委托 `queryLoop()` 并返回 Terminal | `<claude-code-root>/src/query.ts` | `query()` | `[CODE]` | 外层还处理命令生命周期 |
| 核心循环使用可变 State 和 `while (true)` | 同上 | `queryLoop()`、`State` | `[CODE]` | State 在每次 continue 前整体替换 |
| 模型调用通过依赖对象注入 | `<claude-code-root>/src/query/deps.ts` | `QueryDeps.callModel` | `[CODE]` | Fake Model 的源码依据 |
| Assistant 中出现 `tool_use` 会设置 `needsFollowUp` | `<claude-code-root>/src/query.ts` | 模型流处理分支 | `[CODE]` | 同时收集 `toolUseBlocks` |
| 没有 Tool Call 时返回 `completed` | 同上 | `if (!needsFollowUp)` 分支 | `[CODE]` | 真实代码还会执行恢复与 Stop Hook |
| Tool Call 由独立的 `runTools()` 执行 | `<claude-code-root>/src/services/tools/toolOrchestration.ts` | `runTools()` | `[CODE]` | 支持串行和安全并行，本阶段只做串行 |
| Tool Result 被加入下一轮消息 | `<claude-code-root>/src/query.ts` | `messages: [...messagesForQuery, ...assistantMessages, ...toolResults]` | `[CODE]` | Agent 能连续取证的关键 |
| 进入下一轮前检查 `maxTurns` | 同上 | `nextTurnCount > maxTurns` | `[CODE]` | Runtime 的确定性终止条件 |
| Agent Loop 可抽象为 Model、Tool、Event 三个依赖 | 上述调用边界 | 最小 Go 设计 | `[INFERENCE]` | 不是 Claude Code 原始接口名称 |

## 11. 最小手写任务

本阶段建议只新增：

```text
internal/agent/
├── doc.go
└── runner.go
```

`runner.go` 需要由学习者手写：

1. 定义最小 Model 接口：输入 Message 历史，输出一条 Assistant Message。
2. 定义最小 Tool Executor 接口：输入一个 Tool Use Block，输出 Tool Result Block。
3. 定义 Event Handler：接收阶段 01 的 Event。
4. 定义 Runner 配置：Model、Tool、Event Handler、MaxTurns。
5. 实现 `Run`：保存消息并执行模型—工具循环。
6. 在 `cmd/agent/main.go` 手写 Fake Model 和 Fake Tool，跑通两轮过程。

为了保持最快路径，本阶段不拆更多文件，也不做通用 Registry。

### 实际实现

学习者已完成：

- `internal/agent/runner.go`：定义 Model、ToolExecutor、EventHandler 与 Runner；
- `cmd/agent/main.go`：实现 FakeModel、FakeToolExecutor、PrintEventHandler；
- FakeModel 读取消息历史中的 Tool Result 后生成最终答案，而不是依赖调用次数；
- Runtime 将 Tool Result 按 `tool_use_id` 关联并作为 User Message 写回下一轮上下文；
- 模型失败、工具失败和超过 MaxTurns 都会结束本次 Run。

## 12. 验收现象

运行 `go run ./cmd/agent` 后，实际轨迹如下：

```text
1 run.started          message= tool=
2 model.requested      message= tool=
3 model.responded      message=assistant-turn-1 tool=
4 tool.started         message= tool=call-jira-001
5 tool.completed       message= tool=call-jira-001
6 model.requested      message= tool=
7 model.responded      message=assistant-turn-2 tool=
8 run.completed        message=assistant-turn-2 tool=
最终答案：根据工具结果完成诊断：工单 TICKET-26614：商家批量发货时页面提示失败，但抽查订单已经发货成功并生成了运单号。
```

验收重点不是输出文案，而是确认：

- Model 被调用两次；
- Tool 只执行一次；
- 第二次 Model 能看到第一次的 Tool Result；
- 无 Tool Call 时循环正常结束；
- Event 的 Sequence 递增且 RunID 一致。

## 13. 暂不实现

- 真实 Claude、Codex 或 DeepSeek API；
- 流式 Token；
- MCP 与 Tool Registry；
- 权限和调用预算；
- 并行 Tool Call；
- 上下文压缩和大结果落盘；
- Transcript、数据库、SSE 和会话恢复；
- Retry、Fallback Model 和 Stop Hook。

## 14. 下一步

进入阶段 03 Model Adapter：继续保持 Runner 不变，学习如何把内部 Message 转换成模型厂商协议，并把模型响应转换回内部 Assistant Message。
