# 05B：手写最小 MCP Client

> 状态：增强篇 E05 预研，当前核心篇暂不实施  
> 对应 Go 包：`internal/mcp`  
> 对照范围：Claude Code 的 MCP SDK 接入层，以及一个自研 Go Runtime 的 Streamable HTTP MCP Client。  
> 实现边界：只实现 JSON-RPC 2.0、初始化握手、`tools/list`、`tools/call`、Session ID 和关闭；暂不实现 OAuth、SSE 主动通知、重连、并发请求匹配、分页和其他 MCP 能力。

## 1. 为什么已经用了 SDK，还要手写一次

第 05 节已经证明官方 SDK 能完成真实 MCP 调用，但 SDK 隐藏了最关键的协议过程：

```text
Connect
  = initialize
  + 保存协议版本和 Server capabilities
  + 保存 Mcp-Session-Id
  + notifications/initialized
```

`ListTools` 和 `CallTool` 也不是普通业务 HTTP 接口，而是同一个 JSON-RPC 通道上的两个方法。

05B 的目标不是重新造一个生产级 SDK，而是亲手实现这条最小链路，从而能回答：

1. JSON-RPC request、response 和 notification 有什么区别？
2. 为什么调用工具前必须先握手？
3. `Mcp-Session-Id` 从哪里得到，后续怎样携带？
4. HTTP 失败、JSON-RPC 失败和工具业务失败为什么是三种不同语义？
5. 官方 SDK 具体替 Runtime 屏蔽了哪些工作？

## 2. 两类源码实现的分工差异

| 观察项 | Claude Code | 自研 Go Runtime 参考 | 05B 教学实现 |
| --- | --- | --- | --- |
| JSON-RPC 编解码 | 交给 MCP SDK | 自己定义 request / response | 自己实现 |
| 初始化握手 | `client.connect(transport)` | 显式 `initialize` + initialized notification | 自己实现 |
| Transport | SDK 提供 stdio、SSE、HTTP | 分别实现 SSE、Streamable HTTP、stdio | 只做 Streamable HTTP |
| Session ID | SDK 管理 | 从响应头读取，后续请求回传 | 自己保存和回传 |
| 工具发现 | SDK `tools/list` | 自己发 JSON-RPC | 自己实现 |
| 工具调用 | SDK `callTool()` | 自己发 JSON-RPC | 自己实现 |
| 超时、取消 | SDK信号 + 外层超时 | `context.Context` + 生命周期控制 | 只复用 `context.Context` |
| 生产可靠性 | 认证、重连、缓存、进度、结果转换 | 重试、响应上限、错误分类、身份透传 | 本节暂不实现 |

关键结论：Claude Code 并没有绕过 MCP 协议，它只是把协议状态机委托给了 SDK；自研 Runtime 则需要自己承担这部分复杂度。

## 3. 最小协议对象

### 3.1 JSON-RPC Request

有 `id` 的消息表示“请求”，Server 必须返回同一个 `id`：

```json
{
  "jsonrpc": "2.0",
  "id": 1,
  "method": "tools/list",
  "params": {}
}
```

最小 Go 类型需要表达：

```go
type rpcRequest struct {
    JSONRPC string          `json:"jsonrpc"`
    ID      int64           `json:"id"`
    Method  string          `json:"method"`
    Params  json.RawMessage `json:"params,omitempty"`
}
```

### 3.2 JSON-RPC Notification

Notification 没有 `id`，Server 不需要返回业务结果：

```json
{
  "jsonrpc": "2.0",
  "method": "notifications/initialized"
}
```

因此不能为了复用 request 类型而给 notification 随便填一个 `id`；有 `id` 和无 `id` 的协议语义不同。

### 3.3 JSON-RPC Response

成功响应携带 `result`，失败响应携带 `error`：

```go
type rpcResponse struct {
    JSONRPC string          `json:"jsonrpc"`
    ID      *int64          `json:"id,omitempty"`
    Result  json.RawMessage `json:"result,omitempty"`
    Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
    Code    int             `json:"code"`
    Message string          `json:"message"`
    Data    json.RawMessage `json:"data,omitempty"`
}
```

`ID` 使用指针，是为了区分“没有 id”和“id 的零值”。

## 4. 初始化握手

最小客户端连接时依次执行：

```mermaid
sequenceDiagram
    participant C as MinimalClient
    participant S as MCP Server

    C->>S: POST initialize（id=1）
    S-->>C: result + Mcp-Session-Id
    C->>C: 保存 Session ID
    C->>S: POST notifications/initialized（无 id）
    S-->>C: 202 Accepted
    Note over C: 此时才算 Connect 完成
```

`initialize.params` 至少包含：

```json
{
  "protocolVersion": "2025-03-26",
  "capabilities": {},
  "clientInfo": {
    "name": "learn-agent-harness",
    "version": "0.1.0"
  }
}
```

Server 返回的 protocol version、capabilities 和 server info 在生产实现中都应校验和保存。05B 为了聚焦主链路，只要求握手成功并保存 Session ID。

## 5. Streamable HTTP 规则

所有请求都 POST 到同一个 MCP URL，并携带：

```http
Content-Type: application/json
Accept: application/json, text/event-stream
```

初始化响应可能带：

```http
Mcp-Session-Id: <opaque-session-id>
```

这个值由 Server 生成，对客户端是不透明字符串。客户端保存后，在后续 `notifications/initialized`、`tools/list` 和 `tools/call` 请求中原样放回 Header。

05B 只解析 `application/json` 响应。若测试 Server 返回 `text/event-stream`，再增加一个最小 SSE data 行解析器；不要提前实现完整 SSE 长连接。

## 6. 工具发现和调用

### 6.1 `tools/list`

请求：

```json
{
  "jsonrpc": "2.0",
  "id": 2,
  "method": "tools/list",
  "params": {}
}
```

响应中的 `result.tools` 转换为现有的 `RemoteToolDefinition`，再继续复用第 05 节的 `RemoteTool`、`LoadTools` 和 Registry。

这一步很重要：`MinimalClient` 只替换协议实现，Agent Loop 和 Tool Adapter 不应出现新的分支。

### 6.2 `tools/call`

请求：

```json
{
  "jsonrpc": "2.0",
  "id": 3,
  "method": "tools/call",
  "params": {
    "name": "lookup_record",
    "arguments": {
      "id": "demo-001"
    }
  }
}
```

响应中的 `result.isError` 表示工具业务是否失败。它不等于 HTTP 失败，也不等于 JSON-RPC `error`。

## 7. 三层错误模型

| 层级 | 示例 | Go 表达 |
| --- | --- | --- |
| Transport | 连接拒绝、超时、HTTP 500、响应无法读取 | `error` |
| JSON-RPC | `error.code` / `error.message` | `error` |
| Tool result | JSON-RPC 成功，但 `result.isError=true` | `Result{IsError: true}` |

因此公共 `call()` 只负责前两层；`CallTool()` 再把第三层转换成现有 `mcp.Result`。

## 8. 最小状态与文件设计

继续留在 `internal/mcp` 包，避免为了教学引入额外包层级：

```text
internal/mcp/
├── minimal_protocol.go  # JSON-RPC 和 MCP wire types
└── minimal_client.go    # HTTP、Session ID、Connect/ListTools/CallTool/Close
```

`MinimalClient` 最少保存：

```go
type MinimalClient struct {
    config    Config
    http      *http.Client
    nextID    atomic.Int64
    sessionID string
    connected bool
}
```

第一版由 Agent 串行调用，暂时不为 `sessionID` 和请求匹配增加锁。以后学习并发时再补，不在这里提前设计。

## 9. 手写顺序

本节仍然由学习者手写，按下面顺序每次只引入一个复杂度：

1. `minimal_protocol.go`：只定义 JSON-RPC 与 MCP wire types；
2. `NewMinimalClient()`：注入 `Config` 和 `http.Client`；
3. `call()`：构造有 id 的请求、POST、保存 Session ID、解析 response；
4. `notify()`：构造无 id 的 notification，接受 2xx；
5. `Connect()`：`initialize` → `notifications/initialized`；
6. `ListTools()`：调用 `tools/list` 并映射定义；
7. `CallTool()`：调用 `tools/call` 并映射结果；
8. `Close()`：清理本地状态和 idle connections；
9. 在 `cmd/agent` 中仅把 `NewSDKClient` 换成 `NewMinimalClient`；
10. 调用同一个测试 Server，对比两种 Client 的工具名与最终结果。

## 10. 本节暂不实现

- OAuth、动态客户端注册和 Token 刷新；
- stdio、旧式 HTTP+SSE 和 WebSocket；
- Server 主动通知和 `tools/list_changed`；
- `nextCursor` 分页；
- 多请求并发与 response id 匹配表；
- 自动重连和连接池；
- `resources`、`prompts`、roots、elicitation；
- 图片、音频、resource block 和大结果落盘；
- 请求体、响应体大小限制和生产级安全加固。

这些不是不重要，而是不属于“理解 MCP 最小协议闭环”的前置知识。

## 11. 验收标准

源码学习完成标准：

- [x] 能解释 Claude Code 为什么只调用 SDK，而看不到手写 JSON-RPC；
- [x] 能从自研实现中定位 request、response、initialize、notification、Session ID、`tools/list` 和 `tools/call`；
- [x] 已把生产实现裁剪为教学范围；
- [x] 已明确三层错误语义。

Go 实现完成标准：

- [ ] 不引用 MCP SDK 也能连接现有测试 Server；
- [ ] 能发现 `lookup_record`；
- [ ] 能调用该工具并拿到与 SDK Client 等价的结果；
- [ ] `MinimalClient` 满足现有 `Client` 接口；
- [ ] Agent Runner、Registry 和 `RemoteTool` 无需修改；
- [ ] `go test ./...` 通过。

## 12. 源码证据

| 结论 | 证据路径 | 符号 | 等级 |
| --- | --- | --- | --- |
| Claude Code 把连接和握手交给 SDK | `<claude-code-root>/src/services/mcp/client.ts` | `new Client()`、`client.connect(transport)` | `[CODE]` |
| Claude Code 通过 SDK 请求 `tools/list` | 同上 | `fetchToolsForClient()` | `[CODE]` |
| Claude Code 通过 SDK 调用工具并增加外层超时 | 同上 | `callMCPTool()` | `[CODE]` |
| 自研实现显式定义 JSON-RPC request / response | `<reference-runtime-root>/apps/backend/internal/engine/mcpclient.go` | `jsonRPCRequest`、`jsonRPCResponse` | `[CODE]` |
| Streamable HTTP 显式完成初始化握手 | 同上 | `StreamableHTTPMCPClient.Connect()` | `[CODE]` |
| Session ID 从响应头获取并在后续请求携带 | 同上 | `callWithEndUser()`、`notify()` | `[CODE]` |
| 工具发现和调用只是 JSON-RPC 方法 | 同上 | `ListTools()`、`CallTool()` | `[CODE]` |

## 13. 第一个手写任务

先只创建 `internal/mcp/minimal_protocol.go`，定义：

```text
rpcRequest
rpcNotification
rpcResponse
rpcError
initializeParams
implementation
toolsListResult
remoteToolWire
callToolParams
callToolResult
```

这一小步不写 HTTP、不改 `main.go`，只确保 wire types 能表达本节列出的四类消息。写完后再进入 `MinimalClient.call()`。
