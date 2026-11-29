# 03：Model Adapter

> 状态：已完成（源码学习、Go POC、Potemkinx 真实链路验证）  
> 对应 Go 包：`internal/model`  
> 证据范围：Claude Code 客户端 Harness 的 `query/deps.ts`、`services/api/claude.ts`、`services/api/client.ts`、`utils/messages.ts`、`utils/api.ts`。当前源码快照缺少 `src/types/message.*`，本文不猜测缺失类型的完整定义。  
> 在线文档：https://markdown.inshopline.com/docs/57de4732d026c638bc2e5b333645ac33

## 1. 学习目标

本阶段回答五个问题：

1. Agent Loop 为什么不应该直接拼模型 HTTP 请求？
2. 内部 Message 怎样转换成模型厂商协议？
3. Tool Schema、Tool Use 和 Tool Result 怎样跨过模型边界？
4. 模型响应怎样还原成 Runner 能理解的 Assistant Message？
5. 怎样保持 Runner 不变，只替换 Fake Model 与 HTTP Model？

本阶段实现一个最小的 Anthropic Messages 兼容 HTTP Adapter。流式 Token、自动重试、模型 Fallback、Prompt Cache、多供应商路由和成本统计暂不实现；真实调用中出现的 `thinking` 内容块已补充最小透传支持。

## 2. 一句话结论

Model Adapter 是 Agent Runtime 与模型厂商协议之间的防腐层：Runner 只认识内部 Message 和 Model 接口；Adapter 负责系统提示词拆分、消息与 Tool Schema 转换、鉴权与 HTTP 调用、响应归一化和错误翻译。

## 3. Claude Code 中的位置

Claude Code 没有把所有职责塞进一个 `ModelAdapter` 类，而是把边界分散在几组模块中：

| 位置 | 职责 |
| --- | --- |
| `query/deps.ts` | 用 `QueryDeps.callModel` 把 Agent Loop 与真实模型调用解耦，测试可注入 Fake |
| `services/api/claude.ts` | 组装模型请求、调用 SDK、消费流、生成内部 Assistant Message |
| `services/api/client.ts` | 创建 Anthropic、Bedrock、Foundry、Vertex 客户端并处理鉴权、Header、超时 |
| `utils/messages.ts` | 把内部消息规范化为 API 消息，并把 API Content Block 归一化 |
| `utils/api.ts` | 把内部 Tool 转换成模型 API Tool Schema |

它们共同形成模型适配边界，而不是由 Query Loop 直接依赖某个 SDK。

## 4. 主调用链

```mermaid
flowchart LR
    LOOP[queryLoop / Runner] --> PORT[Model 接口]
    PORT --> DEPS[QueryDeps.callModel]
    DEPS --> QMS[queryModelWithStreaming]
    QMS --> NORMALIZE[normalizeMessagesForAPI]
    QMS --> TOOL_SCHEMA[toolToAPISchema]
    QMS --> CLIENT[getAnthropicClient]
    CLIENT --> API[Anthropic Messages API<br/>或兼容 Provider]
    API --> STREAM[Raw Stream Events]
    STREAM --> CONTENT[累积 Content Blocks]
    CONTENT --> RESPONSE[normalizeContentFromAPI]
    RESPONSE --> INTERNAL[内部 Assistant Message]
    INTERNAL --> LOOP
```

阶段 02 的 Runner 已经定义了消费方接口：

```go
type Model interface {
    Call(ctx context.Context, messages []message.Message) (message.Message, error)
}
```

阶段 03 的 HTTP Model 只需要实现它，Runner 不需要知道使用的是 Fake、Anthropic、公司网关还是其他模型。

## 5. 请求侧发生了什么

### 5.1 消息规范化

`normalizeMessagesForAPI()` 会过滤只用于本地展示的消息，并处理模型 API 的结构约束，包括：

- 本地 system 类消息如何进入模型可接受的消息；
- 连续 User Message 的合并；
- 同一个 API 响应产生的 Assistant Content Block 合并；
- Tool Use 输入字段规范化；
- Tool Use 与 Tool Result 的配对修复；
- 不应发送给模型的虚拟消息、错误消息和附件处理。

最小 Go 版只保留三种 Role 和三种 Content Block：

```text
system    -> 请求的 system 字段
user      -> API user message
assistant -> API assistant message

text        -> text block
tool_use    -> tool_use block
tool_result -> user message 中的 tool_result block
```

### 5.2 Tool Schema

Claude Code 通过 `toolToAPISchema()` 把内部工具转换为模型可见的：

```json
{
  "name": "jira.get_issue",
  "description": "读取 Jira 工单",
  "input_schema": {
    "type": "object",
    "properties": {
      "issue_key": {"type": "string"}
    },
    "required": ["issue_key"]
  }
}
```

模型只看到工具名称、说明和输入 Schema；真正的执行函数仍在 Runtime 的 ToolExecutor 中。

### 5.3 请求参数

Claude Code 的真实请求还包含 model、messages、system、tools、tool_choice、max_tokens、thinking、betas、metadata、output_config 和 speed 等字段。

最小 Go POC 只保留：

```text
model
max_tokens
system
messages
tools
```

## 6. 响应侧发生了什么

Claude Code 使用流式接口，累积 `text`、`thinking` 和 `tool_use` 等 Content Block。在一个 Content Block 结束时，通过 `normalizeContentFromAPI()` 转成内部结构，再向 Query Loop 产出 Assistant Message。

最小 Go 版先使用非流式响应：

```json
{
  "id": "msg_001",
  "role": "assistant",
  "content": [
    {"type": "text", "text": "我需要读取工单"},
    {
      "type": "tool_use",
      "id": "call-jira-001",
      "name": "jira.get_issue",
      "input": {"issue_key": "TICKET-26614"}
    }
  ]
}
```

Adapter 转成阶段 01 定义的：

```text
Message
  Role = assistant
  Content[0] = BlockText
  Content[1] = BlockToolUse
```

Runner 因而可以继续使用阶段 02 的判断逻辑，不解析任何厂商 JSON。

## 7. 为什么不能让 Runner 直接依赖 HTTP 协议

如果 Runner 直接拼 JSON，会同时承担：

- Agent Loop；
- 模型鉴权和 URL；
- 厂商 Role 与 Content Block 协议；
- Tool Schema；
- HTTP 状态码和错误体；
- 流式事件解析；
- 模型切换。

这样替换模型就必须修改循环，Fake Model 也无法轻量注入。正确依赖方向是：

```text
internal/agent 定义 Model 接口
internal/model 实现该接口
cmd/agent 负责组装具体实现
```

接口属于使用方 `internal/agent`，而不是实现方 `internal/model`，这是依赖倒置。

## 8. 最小 Go 设计

本阶段建议新增：

```text
internal/model/
└── anthropic.go
```

最小结构：

```go
type AnthropicModel struct {
    Client       *http.Client
    BaseURL      string
    APIKey       string
    Model        string
    MaxTokens    int
    SystemPrompt string
    Tools        []ToolSchema
}
```

`AnthropicModel.Call()` 的顺序：

1. 遍历内部 messages；
2. 提取 system 内容；
3. 把 user、assistant 和 Content Block 转换成 API DTO；
4. 组装 tools；
5. 使用 `http.NewRequestWithContext()` 创建请求；
6. 调用注入的 `http.Client`；
7. 非 2xx 时读取有限长度错误体并返回错误；
8. 解析响应；
9. 转成内部 Assistant Message；
10. 返回给 Runner。

### 配置与凭据边界

`BaseURL`、`APIKey`、模型名和超时由 `cmd/agent` 或部署配置注入。Adapter 不读取项目 `.env` 文件，也不在源码里硬编码 Token。

### 为什么注入 `*http.Client`

- 调用方统一配置 Timeout、代理和连接池；
- 后续可以替换 Transport；
- Adapter 不负责创建全局默认客户端；
- 便于用本地 Stub 验证序列化，而不访问真实模型。

## 9. 错误边界

最小版至少区分：

| 错误 | Adapter 行为 |
| --- | --- |
| 内部消息无法转换 | 直接返回带上下文的 error，不发 HTTP |
| 创建请求失败 | 返回 error |
| 网络或 Context 取消 | 保留原 error，供 Runner 结束 Run |
| HTTP 非 2xx | 返回状态码与截断后的错误信息 |
| 响应 JSON 无法解析 | 返回协议解析 error |
| 响应没有 Assistant Content | 返回协议错误，不伪造答案 |
| Tool Use Input 不是合法 JSON | 返回协议错误或保留原始值，策略必须明确 |

Claude Code 真实实现还通过 `withRetry()` 处理重试，通过 `FallbackTriggeredError` 触发模型切换，并在流失败时回退非流式请求。本阶段只学习边界，不复制这些恢复策略。

## 10. 源码证据

| 结论 | 证据文件 | 符号或位置 | 等级 | 备注 |
| --- | --- | --- | --- | --- |
| Agent Loop 通过依赖调用模型 | `<claude-code-root>/src/query/deps.ts` | `QueryDeps.callModel`、`productionDeps()` | `[CODE]` | 生产实现是 `queryModelWithStreaming`，测试可注入 Fake |
| 模型入口接收 messages、system、tools、signal 与 options | `<claude-code-root>/src/services/api/claude.ts` | `queryModelWithStreaming()` | `[CODE]` | 返回 AsyncGenerator |
| 请求前规范化内部消息 | 同上 | `normalizeMessagesForAPI(messages, filteredTools)` | `[CODE]` | 后续还修复 Tool 配对和清理不兼容块 |
| 内部 Tool 被转换成 API Schema | `<claude-code-root>/src/utils/api.ts` | `toolToAPISchema()` | `[CODE]` | 名称、说明、JSON input_schema |
| 客户端创建与供应商选择独立 | `<claude-code-root>/src/services/api/client.ts` | `getAnthropicClient()` | `[CODE]` | 支持 First Party、Bedrock、Foundry、Vertex |
| 主请求通过 Anthropic SDK 发起流式调用 | `<claude-code-root>/src/services/api/claude.ts` | `anthropic.beta.messages.create({...params, stream: true})` | `[CODE]` | 传入 AbortSignal |
| API Content Block 被归一化 | `<claude-code-root>/src/utils/messages.ts` | `normalizeContentFromAPI()` | `[CODE]` | Tool Input 字符串会尝试解析为对象 |
| Tool Use 与 Tool Result 会检查配对 | 同上 | `ensureToolResultPairing()` | `[CODE]` | 可修复或在严格模式拒绝损坏轨迹 |
| 当前源码快照缺失核心 Message 类型文件 | `<claude-code-root>/src/types/` | 未找到 `message.ts` / `message.tsx` | `[CODE]` | 本文只依据调用点描述边界，不补造完整类型 |

## 11. 与交易工单 Agent 的关系

生产环境可能使用公司模型网关而不是 Anthropic 直连。Model Adapter 让工单 Runtime 保持稳定：

```text
Runner
  ├── AnthropicModel
  ├── PotemkinxModel
  ├── DeepSeekModel
  └── FakeModel
```

不同实现只处理协议、鉴权、模型参数和响应转换。具体工单诊断流程、ToolExecutor、事件和任务状态不应写进 Model Adapter。

## 12. 最小手写任务

按以下顺序手写，不一次展开全部代码：

1. 定义 Anthropic 请求与响应 DTO；
2. 编写内部 Message 到 API Message 的转换函数；
3. 编写 API Response 到内部 Assistant Message 的转换函数；
4. 定义 `AnthropicModel` 配置；
5. 实现非流式 `Call()`；
6. 在 `cmd/agent` 中把 FakeModel 替换为 AnthropicModel；
7. 用本地 Stub 或可用模型网关验证，Runner 不修改。

## 13. 验收标准

- FakeModel 和 AnthropicModel 都满足同一个 `agent.Model` 接口；
- Runner 不因接入 HTTP Model 而修改；
- system、user、assistant 能正确映射；
- tool_use 和 tool_result 的 ID 不丢失；
- Context 取消可以中止 HTTP 请求；
- 非 2xx、非法 JSON 和空响应能返回清晰错误；
- 不在代码和日志中输出 API Token。

## 14. 暂不实现

- Streaming 与逐 Token 事件，留到 Event Stream；
- 自动重试、退避和模型 Fallback；
- Prompt Cache、Thinking、Betas 和结构化输出；
- Bedrock、Vertex、Foundry 和多供应商路由；
- Token、费用和限流统计；
- Tool Registry 的 Schema 自动生成，留到阶段 04。

## 15. 实践结果

- `AnthropicModel` 已实现与 Runner 共用的 `agent.Model` 接口；
- 已通过 Potemkinx `/anthropic/v1/messages` 完成真实模型调用；
- 已完成 `tool_use → FakeToolExecutor → tool_result → 再次调用模型 → 最终答案` 闭环；
- 真实返回暴露了 `thinking` 内容块，内部 Message 与 Anthropic DTO 已补充原样透传；
- Runner 未因模型实现变化而修改，验证了 Model Adapter 边界；
- `go test ./...` 编译检查通过（当前按学习计划不新增测试文件）。

## 16. 下一步

进入阶段 04：Tool Registry。把目前写死在 `cmd/agent` 中的工具 Schema 和执行逻辑抽成可注册、可发现、可统一调用的工具系统。
