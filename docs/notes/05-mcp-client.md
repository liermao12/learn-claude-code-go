# 05：MCP Client

> 状态：源码与 Go POC 均已完成，Fake Client 和官方 SDK Client 已分别验证
> 对应 Go 包：`internal/mcp`
> 证据范围：Claude Code 客户端 Harness 的 `services/mcp/types.ts`、`services/mcp/client.ts`、`services/mcp/mcpStringUtils.ts`、`services/mcp/useManageMCPConnections.ts`、`tools/MCPTool/MCPTool.ts` 与 `tools.ts`。
> 边界：本阶段只学习 MCP 连接、能力协商、工具发现、Tool 适配、工具调用和结果转换；权限、Hook、预算、大结果落盘和会话持久化留到后续阶段。

## 1. 学习目标

本阶段回答七个问题：

1. MCP 在 Agent Harness 中处于什么位置？
2. 为什么 MCP Client 不是一次普通 HTTP 请求，而是一个有生命周期的连接？
3. Runtime 如何从 MCP Server 发现工具？
4. 远端 MCP Tool 如何映射成阶段 04 的统一 `tool.Tool`？
5. Agent Loop 调用 MCP Tool 时，`tool_use_id`、参数和结果怎样流转？
6. 连接错误、协议错误和工具业务错误应该怎样区分？
7. 最小 Go POC 应保留哪些机制，又应延后哪些生产能力？

## 2. 一句话结论

MCP Client 是“远端能力适配层”，不是新的 Agent Loop：它连接 MCP Server，通过 `tools/list` 获取工具合同，把每个远端工具包装成 Runtime 已认识的统一 Tool；模型发起 `tool_use` 后，原有 Runner 仍按相同路径查找和执行工具，只是在 Tool 内部通过 `tools/call` 调用远端能力。

## 3. MCP 在 Harness 中的位置

```mermaid
flowchart LR
    MODEL[模型] -->|tool_use| LOOP[Agent Loop]
    LOOP --> REG[Tool Registry]

    BUILTIN[内置 Tool] --> REG
    SERVER[MCP Server] -->|连接与握手| CLIENT[MCP Client]
    CLIENT -->|tools/list| ADAPTER[MCP Tool Adapter]
    ADAPTER -->|注册为统一 Tool| REG

    REG -->|执行 MCP Tool| ADAPTER
    ADAPTER -->|tools/call| SERVER
    SERVER -->|content / structuredContent / isError| ADAPTER
    ADAPTER -->|tool_result| LOOP
    LOOP --> MODEL
```

关键边界：

- Agent Loop 不需要知道工具来自本地还是 MCP；
- MCP Client 不决定下一步推理，只提供远端工具能力；
- Tool Adapter 隔离 MCP 协议与 Runtime Tool 接口；
- Registry 是模型可见工具与实际执行工具的统一入口。

## 4. 源码中的四层结构

| 层 | Claude Code 中的职责 | 最小 Go 对应物 |
| --- | --- | --- |
| 配置与状态 | 描述 transport、认证信息、连接状态 | `Config`、`ConnectionState` |
| 协议 Client | 建立连接、握手、请求 `tools/list` / `tools/call` | `Client` |
| Tool Adapter | 把 MCP Tool 包装成统一 Tool | `RemoteTool` |
| Runtime 集成 | 与内置 Tool 合并、去重、交给 Agent Loop | 复用阶段 04 `Registry` |

Claude Code 支持 stdio、Streamable HTTP、SSE、WebSocket 和进程内 SDK 等多种 transport。它们最终都收口到同一个 MCP SDK `Client`，上层工具发现和调用不再关心底层传输。

## 5. 连接不是一次请求，而是状态机

`types.ts` 将 MCP Server 连接表示为联合状态，包括：

```text
pending
connected
failed
needs-auth
disabled
```

一次成功连接至少完成以下事情：

1. 根据配置创建 transport；
2. 创建 MCP SDK Client，并声明客户端能力；
3. `client.connect(transport)` 完成初始化握手；
4. 读取 Server capabilities、版本和 instructions；
5. 注册请求、错误和关闭处理器；
6. 保存 cleanup 函数；
7. 连接关闭时清理连接缓存和工具发现缓存，让下一次操作可以重连。

Claude Code 还为连接增加超时、认证恢复、掉线检测、重连和子进程退出升级。这些属于生产可靠性，不应在第一个 Go POC 中一次照搬。

## 6. 能力协商先于工具发现

连接成功后，Claude Code 先读取 Server capabilities：

```text
tools
resources
prompts
resources.subscribe
```

只有 Server 声明 `tools` 能力，才发起 `tools/list`。这避免了对不支持工具的 Server 发送无效请求。

Server instructions 也会被保存，但会限制最大长度。它说明连接元数据也可能进入模型上下文，因此必须有容量边界。

## 7. `tools/list` 如何变成统一 Tool

Claude Code 的 `fetchToolsForClient()` 做了下面几步：

1. 检查连接状态和 `capabilities.tools`；
2. 请求 `tools/list`；
3. 清理 Server 返回的文本数据；
4. 为工具生成全限定名；
5. 把远端 `description`、`inputSchema` 和 annotations 映射到统一 Tool；
6. 为 Tool 注入 `call()`，内部再执行 `tools/call`；
7. 过滤不应暴露的工具；
8. 缓存结果。

全限定名采用类似下面的形式：

```text
mcp__<server>__<tool>
```

这样可以避免不同 Server 的同名工具发生冲突，也能让权限规则精确匹配某个远端工具。

### 7.1 Schema 必须来自 Server

MCP `tools/list` 返回的 `inputSchema` 被直接作为 Tool 的输入 JSON Schema。Runtime 不应该再维护一份手写副本，否则 Server 升级后很容易漂移。

### 7.2 Annotations 是提示，不是安全边界

Claude Code 会读取 `readOnlyHint`、`destructiveHint`、`openWorldHint` 等 annotations，用于并发、权限和展示判断。但这些值来自远端 Server，不能单独作为可信安全边界；真正的白名单和执行前拦截仍应由 Runtime 控制。

## 8. 一次 MCP 工具调用的数据流

```mermaid
sequenceDiagram
    participant M as Model
    participant R as Agent Runner
    participant T as MCP Tool Adapter
    participant C as MCP Client
    participant S as MCP Server

    M->>R: tool_use(id, name, input)
    R->>T: Call(ctx, input)
    T->>C: CallTool(tool, arguments)
    C->>S: tools/call
    S-->>C: content / structuredContent / isError
    C-->>T: normalized result
    T-->>R: tool_result(tool_use_id, content)
    R-->>M: 回填工具结果
```

这里有两个不同的标识：

- `tool_use_id`：由模型生成，用于把返回的 `tool_result` 与本轮调用配对；
- MCP tool name：由 Server 定义，用于 `tools/call` 定位远端工具。

`tool_use_id` 属于 Agent/模型消息协议。MCP Client 可以把它放进扩展元数据用于追踪，但 Runtime 不能依赖 MCP Server 帮它维护这层配对关系。

## 9. 调用控制与结果转换

Claude Code 的工具调用路径包含：

- 从 `context` 取得取消信号；
- 同时设置 SDK timeout 和外层 timeout；
- 接收进度通知；
- 识别认证失效和 Session 失效；
- Session 失效后最多重新建立连接并重试一次；
- 把结果转换成模型消息可接受的内容块。

MCP 结果不只是一段字符串，可能包含：

```text
text
image
audio
resource
resource_link
structuredContent
```

Claude Code 会对图片做尺寸处理，对二进制资源落盘，对结构化结果序列化，并对超大结果做截断或落盘。这说明“协议结果”不能未经处理直接塞进模型上下文。

当前 Go POC 将 MCP `content` 内容块和 `structuredContent` 一并序列化后交给模型，避免适配层只取文本而静默丢失图片、资源等内容。后续 Artifact Store 阶段再负责图片、二进制和超大结果的落盘与按需读取。

## 10. 三类失败必须分开

| 失败类型 | 例子 | 最小 Runtime 行为 |
| --- | --- | --- |
| 连接/协议失败 | 无法连接、超时、连接关闭、响应格式错误 | 返回 Go `error`，本次调用失败 |
| 运行控制失败 | `context.Canceled`、Deadline | 原样向上传递，终止当前运行 |
| 工具业务失败 | Server 正常响应，但结果表示工具执行失败 | 转成 `tool_result.is_error=true`，让模型决定重试或换路 |

源码当前会把 MCP `isError=true` 包装成专门错误，再由上层 Tool 执行链转换为模型可见的错误结果。实现时不必照搬相同异常类，但必须保留语义区别。

## 11. 工具列表为什么要刷新

Claude Code 会缓存 `tools/list`，避免每轮模型调用都重新拉取。但工具集合不是永久不变的：

- 配置变化时需要重连；
- 连接关闭时清理连接和发现缓存；
- 收到 `tools/list_changed` 通知时删除旧缓存并重新发现工具。

因此 Registry 不能只支持进程启动时的一次性静态注册。生产版需要按 Server 维度替换其工具集合。第一个 POC 先采用“启动时发现一次”，动态刷新作为下一步增强。

## 12. 最小 Go 设计

### 12.1 Config

第一版只选择一种网络 transport，避免同时学习子进程管理和协议适配：

```go
type Config struct {
    Name    string
    URL     string
    Headers map[string]string
}
```

认证值只从环境变量或调用方注入，不写进代码和学习笔记。

### 12.2 Client 边界

```go
type Client interface {
    Connect(ctx context.Context) error
    ListTools(ctx context.Context) ([]RemoteToolDefinition, error)
    CallTool(ctx context.Context, name string, input json.RawMessage) (Result, error)
    Close() error
}
```

接口先表达 Harness 需要什么，不把具体 MCP SDK 类型泄漏到 Agent Runner。

### 12.3 远端工具定义

```go
type RemoteToolDefinition struct {
    Name        string
    Description string
    InputSchema json.RawMessage
}
```

### 12.4 Tool Adapter

```go
type RemoteTool struct {
    serverName string
    remoteName string
    definition tool.Definition
    client     Client
}
```

它实现阶段 04 的 `tool.Tool`：

- `Definition()` 返回带 Server 命名空间的名称和远端 Schema；
- `Validate()` 至少验证 input 是 JSON object；
- `Call()` 去掉本地命名空间，用原始 remote name 调 `Client.CallTool()`；
- 结果转换成阶段 04 已接受的文本结果。

### 12.5 Loader

增加一个很薄的加载函数：

```text
Connect
  → ListTools
  → 每个定义构造 RemoteTool
  → Register 到阶段 04 Registry
```

Agent Runner 和 Model Adapter 不需要新增 MCP 分支。

## 13. 最小实现顺序

学习者手写时按以下顺序推进：

1. 先定义 `Config`、`Client`、`RemoteToolDefinition`、`Result`；
2. 用 `FakeMCPClient` 返回两个远端工具；
3. 实现 `RemoteTool` 适配阶段 04 `tool.Tool`；
4. 把发现到的工具注册进 Registry；
5. 用 Fake Model 验证“发现 → 模型调用 → MCP Call → tool_result → 最终答案”；
6. Fake 链路稳定后，再选择 Go MCP SDK 接测试 Server；
7. 最后补取消、超时和关闭连接。

先用 Fake Client 的原因是：它能单独验证 Tool Adapter 和 Agent Loop 集成，避免网络、认证和 Server 行为掩盖 Harness 自身的问题。

## 14. 本阶段暂不实现

- stdio 子进程和多 transport；
- OAuth 和认证刷新；
- `resources`、`prompts`、elicitation；
- `tools/list_changed` 动态刷新；
- 连接池、自动重连和多 Server 并发连接；
- MCP Tool annotations 驱动权限或并发；
- 图片、音频和资源块；
- 超大结果落盘；
- Hook、白名单、调用预算与审批。

这些能力在源码中都存在，但不是理解 MCP Tool 主链路的前置条件。

## 15. 实现与验证结果

本阶段最终保留两种 `Client` 实现，共用同一个接口、Tool Adapter、Registry 和 Agent Loop：

```text
Client
├── FakeClient   # 确定性验证发现与调用闭环
└── SDKClient    # 官方 Go MCP SDK + Streamable HTTP
```

最小实现由以下角色组成：

| 文件 | 职责 |
| --- | --- |
| `internal/mcp/types.go` | 定义 Runtime 所需的稳定 Client 边界 |
| `internal/mcp/fake_client.go` | 提供确定性的远端工具定义和结果 |
| `internal/mcp/remote_tool.go` | 将远端 MCP Tool 适配为统一 `tool.Tool` |
| `internal/mcp/loader.go` | Connect → ListTools → 注册到 Registry |
| `internal/mcp/sdk_client.go` | 通过官方 Go SDK 完成连接、发现、调用和关闭 |
| `internal/mcp/header_transport.go` | 在 SDK 创建的每次 HTTP 请求发出前注入固定 Header |
| `cmd/mcp-server/main.go` | 提供用于真实联调的最小 Streamable HTTP Server |

真实联调链路已经跑通：

```text
Agent Runner
  → RemoteTool
  → SDKClient
  → Streamable HTTP
  → learning-mcp-server.lookup_record
  → MCP Content Block
  → tool_result
  → FakeModel 最终答案
```

实际发现的工具名为 `mcp__local__lookup_record`。测试 Server 强制校验 `X-Learning-Client`，因此成功连接也同时验证了自定义 Header 已覆盖初始化、工具发现和工具调用请求。

最终输出中保留了下面的 JSON 外壳：

```json
{"content":[{"type":"text","text":"record \"demo-001\" found: status=active"}]}
```

这是有意保留 MCP Content Block，而不是调用失败。当前 FakeModel 只是拼接原始工具结果；真实模型会读取内容块后生成自然语言。是否把大结果或多模态内容落盘，留到 Artifact Store 阶段解决。

全项目 `go test ./...` 编译验证通过。

## 16. 源码证据

| 结论 | 证据文件 | 符号或位置 | 等级 |
| --- | --- | --- | --- |
| MCP 支持多种 transport 和显式连接状态 | `<claude-code-root>/src/services/mcp/types.ts` | Server config 与 `MCPServerConnection` | `[CODE]` |
| transport 最终收口到同一 SDK Client | `<claude-code-root>/src/services/mcp/client.ts` | `connectToServer()` | `[CODE]` |
| 连接后读取 capabilities、版本与 instructions | 同上 | `getServerCapabilities()`、`getServerVersion()`、`getInstructions()` | `[CODE]` |
| 关闭连接时清理连接与发现缓存 | 同上 | `client.onclose` | `[CODE]` |
| 只在 Server 支持 tools 时请求工具列表 | 同上 | `fetchToolsForClient()` | `[CODE]` |
| MCP Tool 被转换成统一 Tool | 同上 | `fetchToolsForClient()` 中 Tool mapping | `[CODE]` |
| 工具使用 Server + Tool 的全限定名 | `<claude-code-root>/src/services/mcp/mcpStringUtils.ts` | `buildMcpToolName()` | `[CODE]` |
| MCP Tool 使用通用 Tool 默认实现，再按远端定义覆盖 | `<claude-code-root>/src/tools/MCPTool/MCPTool.ts` | `MCPTool` | `[CODE]` |
| 内置 Tool 与 MCP Tool 合并进入同一工具池 | `<claude-code-root>/src/tools.ts` | `assembleToolPool()` | `[CODE]` |
| MCP 工具调用支持取消、超时和进度 | `<claude-code-root>/src/services/mcp/client.ts` | `callMCPTool()` | `[CODE]` |
| MCP 结果按 content 类型转换 | 同上 | `transformResultContent()`、`transformMCPResult()` | `[CODE]` |
| 工具列表变更通知会触发重新发现 | `<claude-code-root>/src/services/mcp/useManageMCPConnections.ts` | `tools/list_changed` handler | `[CODE]` |

## 17. 验收标准

源码学习阶段完成标准：

- 能解释 MCP Client、MCP Server、Tool Adapter、Registry 和 Agent Loop 的边界；
- 能画出 `tools/list` 到统一 Tool 的映射链；
- 能解释 `tool_use_id` 为什么仍由 Agent Runtime 维护；
- 能区分连接失败与工具业务失败；
- 已定义最小 Go 范围，没有把 Claude Code 的全部生产能力一次搬进 POC。

Go POC 完成情况：

- [x] Fake MCP Client 能发现至少一个工具；
- [x] 远端工具只注册一次，模型 Schema 与执行实现同源；
- [x] Fake Model 能调用该工具并得到最终答案；
- [x] 官方 SDK Client 能连接真实测试 Server 并完成 `tools/list`、`tools/call`；
- [x] 固定 Header 能注入 SDK 创建的所有 HTTP 请求；
- [x] 正常结束时能关闭 Client；
- [ ] 超时和主动取消的故障注入与事件表现留到阶段 06 统一验证。

## 18. 下一步学习任务

先让当前 `SDKClient` 接入一个真实 MCP Server，验证认证 Header、初始化握手和真实工具目录。完成真实接入后，核心篇进入阶段 06：Hook / Permission / Budget / Cancel。

不依赖 SDK 手写 `MinimalClient` 的练习已移到增强篇 E05，不阻塞核心学习主线。

## 19. 真实 Sage MCP 联调结果

当前 `cmd/agent` 已支持通过环境变量切换 MCP Server：

```text
MCP_BASE_URL
MCP_SERVER_NAME
MCP_API_TOKEN
MCP_END_USER
MCP_LIST_ONLY
```

认证 Token 只通过运行环境注入，不写入源码、日志或学习笔记。设置 `MCP_LIST_ONLY=true` 后，程序只验证连接与工具发现，不会让当前固定脚本的 Fake Model 误调用远端工具。

真实联调结果：

- MCP 初始化握手成功；
- Bearer Token 和 End User Header 生效；
- `tools/list` 成功返回并注册 49 个工具；
- 工具类型覆盖工单、知识库、源码、日志和订单查询等能力；
- Client 正常关闭，进程退出码为 `0`。

这次验证证明 `SDKClient → Streamable HTTP → Sage MCP` 接入链已经成立。尚未验证的是具体 `tools/call`；下一步可以选择一个无副作用工具做只读探针，再恢复真实 Model Adapter，让模型根据远端 Schema 自主选择工具。
