# 01：Message / Event Model

> 状态：源码已验证，学习者已完成最小 Go POC  
> 对应 Go 包：`internal/message`、`internal/event`  
> 证据范围：Claude Code 客户端 Harness 源码快照；缺失的内部类型文件不做猜测。
> https://markdown.inshopline.com/docs/2fedd54d696f8d9cbe49774c31b66135#01message--event-model

## 1. 学习目标

本阶段回答四个问题：

1. 哪些数据会进入模型上下文？
2. Tool Call 和 Tool Result 如何关联？
3. 哪些数据只用于 SDK、UI、观测或持久化？
4. Go POC 应该怎样定义稳定而最小的数据协议？

本阶段不实现 Agent Loop、真实模型流、工具执行、数据库和 SSE。

## 2. 在 Claude Code 中的位置

Claude Code 至少存在三种相关但用途不同的数据：

| 数据 | 用途 | 典型内容 |
| --- | --- | --- |
| 内部 `Message` | Query Loop 的工作消息和 Transcript 输入 | assistant、user、system、progress、attachment |
| 模型 API Content Block | 真正进入模型请求或由模型响应产生 | text、thinking、tool_use、tool_result |
| `SDKMessage` | Headless/SDK 对外事件流 | user、assistant、stream_event、system、result、progress |

`QueryEngine.submitMessage()` 维护内部消息列表，调用 `query()`，再按消息类型决定是否加入工作消息、持久化 Transcript，以及是否转换成 SDK 事件向外输出。

## 3. 主执行链路

```mermaid
sequenceDiagram
    autonumber
    participant Q as QueryEngine
    participant M as Model API
    participant T as Tool Runtime
    participant C as Model Context
    participant E as SDK / Event Consumer
    participant S as Transcript

    Q->>M: user/system messages + tool schemas
    M-->>Q: assistant blocks
    Q->>E: assistant / stream event
    Q->>S: append assistant message

    alt assistant 包含 tool_use
        Q->>T: tool_use.id + name + input
        T-->>Q: tool result / error
        Q->>C: user message 中加入 tool_result
        Note over Q,C: tool_result.tool_use_id 对应 tool_use.id
        Q->>E: tool progress / tool result event
        Q->>S: append progress and result
        Q->>M: 带 Tool Result 的下一轮上下文
    else assistant 直接给出答案
        Q->>E: result success / error
        Q->>S: flush transcript
    end
```

## 4. 核心数据结构

### 4.1 模型可见 Message

最小模型消息包含：

- `id`：消息稳定标识；
- `role`：system、user、assistant；
- `content[]`：按顺序保存多个内容块；
- `created_at`：便于持久化与排查，不参与模型语义。

最小内容块包含：

- `text`：普通文本；
- `tool_use`：模型提出的工具名、调用 ID 和 JSON 入参；
- `tool_result`：Runtime 返回的结果、错误标志和对应的 Tool Call ID。

### 4.2 Runtime Event

Runtime Event 不直接等同于模型消息。统一事件信封包含：

- `sequence`：一次 Run 内严格递增；
- `type`：事件类别；
- `run_id`：所属任务；
- `at`：发生时间；
- `message_id`、`tool_call_id`：可选关联字段；
- `payload`：不同事件的 JSON 数据。

第一阶段只覆盖 Run、Model、Tool 三组事件，足够支撑后续 Agent Loop 和轨迹回放。

## 5. 源码证据

| 结论 | 证据文件 | 符号或代码位置 | 等级 | 备注 |
| --- | --- | --- | --- | --- |
| SDK 公开消息采用带 `type` 的联合结构 | `<claude-code-root>/src/entrypoints/sdk/coreSchemas.ts` | `SDKMessageSchema` | `[CODE]` | 包含消息、系统状态、流式和结果事件 |
| Assistant 与 User 消息都带 UUID 和 Session ID | 同上 | `SDKAssistantMessageSchema`、`SDKUserMessageSchema` | `[CODE]` | User 的部分字段可选 |
| Tool Result 使用 `tool_use_id` 回指 Tool Use | `<claude-code-root>/src/utils/messages.ts` | `createToolResultStopMessage()` 及 Tool Result 配对逻辑 | `[CODE]` | Tool Use 自身包含 `id` |
| Tool Result 被包装成 User Message 回填 | `<claude-code-root>/src/services/tools/toolExecution.ts` | `createUserMessage({ content: [{ type: 'tool_result', ... }] })` | `[CODE]` | 这是 Claude API 的消息形态 |
| QueryEngine 按 assistant、progress、user、stream_event、attachment、system 分支处理 | `<claude-code-root>/src/QueryEngine.ts` | `submitMessage()` 内的 `switch (message.type)` | `[CODE]` | 不同类型的持久化和 SDK 输出行为不同 |
| 最终结果是独立 SDK Result，包含状态、耗时、轮数、成本和 Usage | `<claude-code-root>/src/entrypoints/sdk/coreSchemas.ts` | `SDKResultSuccessSchema`、`SDKResultErrorSchema` | `[CODE]` | 不属于下一轮模型上下文 |
| Transcript 采用追加写入，并维护消息链和压缩边界 | `<claude-code-root>/src/utils/sessionStorage.ts` | `appendEntry()` 及相关注释 | `[CODE]` | 阶段 09 再深入 |
| 模型消息和运行事件在 Go POC 中应使用不同类型 | 上述分支处理和消费方差异 | 设计归纳 | `[INFERENCE]` | 不是照抄 Claude Code 类型布局 |

## 6. 关键设计原则

### 6.1 Tool Call 必须可关联

工具结果不能只记录“某工具返回了什么”。必须携带稳定的 `tool_use_id`，否则并发工具、失败重试和会话恢复都无法确定结果属于哪次调用。

### 6.2 Message 与 Event 分离

Message 只表达模型需要理解的对话事实；Event 表达 Runtime 发生过什么。UI 进度、成本、重试和任务状态不应为了展示方便全部塞进模型上下文。

### 6.3 Event 使用稳定信封

事件类型可以增加，但 `sequence`、`run_id`、关联 ID 和 Payload 形式保持稳定，后续才容易接 Event Store、SSE 和 Workbench。

### 6.4 Canonical Model 不等于厂商协议

Claude API 把 Tool Result 放进 User Message；其他模型可能使用独立 `tool` role。Go 核心先使用稳定的内部 Content Block，由阶段 03 的 Model Adapter 转换成厂商协议。

## 7. 后续需要补充的边界和异常处理

下面是进入生产化前需要增加的约束，当前最小版本尚未用代码强制执行：

- Message ID、Role 和 Content 不能为空。
- `tool_use` 必须具有调用 ID、工具名和合法 JSON 入参。
- `tool_result` 必须具有对应 Tool Call ID。
- Tool Result 不能出现在 assistant 消息中，Tool Use 不能出现在 user 消息中。
- Event 必须具有正整数序号、合法类型和 Run ID。
- 同一批回放事件必须属于同一 Run，序号必须连续。
- Run 结束后再出现事件视为损坏轨迹。

## 8. 优点与代价

优点：协议边界清晰，模型适配、事件展示和会话持久化可以独立演进；后续不会因为新增一个 UI 事件就修改模型上下文结构。

代价：Model Adapter 需要显式转换内部 Message；Event 和 Message 之间也需要保存关联 ID，类型数量比“一份大 JSON”更多。

## 9. 对交易工单 Agent 的启发

- Jira、日志、订单工具的每一次调用都要保留 Tool Call ID。
- 给模型看的日志摘要与 Workbench 展示的完整调用结果可以不同。
- Workbench 的“诊断轨迹”应消费 Runtime Event，而不是直接解析模型上下文。
- 诊断重放应依赖有序 Event，而不是根据页面文本猜测任务状态。

## 10. Go 最小实现设计

### `internal/message`

- `Message`：ID、Role、Content、CreatedAt；
- `ContentBlock`：text、tool_use、tool_result 三种判别类型；
- `Role`：system、user、assistant；
- `BlockType`：区分普通文本、工具调用和工具结果；
- `ToolUseID`：关联工具请求和工具结果。

### `internal/event`

- `Event`：稳定事件信封；
- `EventType`：Run、Model、Tool 的开始、完成和失败；
- `Sequence`、`RunID` 和关联 ID：为后续事件排序、展示和持久化预留稳定字段；
- `Payload`：保留不同事件的扩展数据。

## 11. 暂不实现

- thinking、image、citation 等内容块；
- 厂商 API 类型转换；
- Token Usage 的完整结构；
- 流式 Token 增量事件；
- Message / Event 的构造函数与 Validate；
- Event Replay 与 RunSnapshot；
- Event Store、SSE、数据库和多 Pod；
- Transcript 的父子消息链与 Compact Boundary。

## 12. 验证记录

学习者手写完成：

- `internal/message/message.go`
- `internal/event/event.go`

最终执行：

```bash
gofmt -d internal/message/message.go internal/event/event.go
GOCACHE=/private/tmp/learn-claude-code-go-cache go build ./internal/message ./internal/event
GOCACHE=/private/tmp/learn-claude-code-go-cache go test -count=1 ./...
```

结果：格式化无差异，两个包构建成功，全仓测试命令退出码为 0。当前仓库尚未编写行为测试，因此这里只证明结构可以编译，不代表校验和回放行为已实现。
