# 04：Tool System

> 状态：源码已验证，等待学习者手写 Go POC  
> 对应 Go 包：`internal/tool`  
> 证据范围：Claude Code 客户端 Harness 的 `Tool.ts`、`tools.ts`、`services/tools/toolExecution.ts`、`services/tools/StreamingToolExecutor.ts`、`utils/api.ts` 与具体工具实现。  
> 边界：本阶段只学习工具定义、注册、查找、参数校验、调用和结果回填；Hook、权限、预算、取消、并发和 MCP 留到后续阶段。
> 在线文档：https://markdown.inshopline.com/docs/b2c71cffd8ad3d33f09037645c192b1f

## 1. 学习目标

本阶段回答六个问题：

1. 一个工具除了执行函数，还需要描述哪些信息？
2. 模型看到的 Tool Schema 与 Runtime 执行的 Tool 如何保持同源？
3. Runtime 如何根据模型返回的工具名找到真正的实现？
4. 为什么模型生成的工具参数必须在执行前确定性校验？
5. 工具找不到、参数错误、执行失败时，为什么通常要回填 `is_error=true`，而不是直接终止 Agent Loop？
6. 怎样把当前写死的 `FakeToolExecutor` 和 `AnthropicModel.Tools` 收口到同一个 Registry？

## 2. 一句话结论

Tool System 是模型协议和真实能力之间的确定性边界：同一个 Tool 定义同时提供模型可见的名称、说明、输入 Schema，以及 Runtime 可调用的校验和执行逻辑；Registry 负责注册与查找，Executor 负责把每次 `tool_use` 稳定地转换成对应的 `tool_result`。

## 3. Claude Code 中的位置

| 位置 | 职责 |
| --- | --- |
| `src/Tool.ts` | 定义 `Tool`、`ToolResult`、`ValidationResult`、`findToolByName()` 和 `buildTool()` |
| `src/tools.ts` | 组装内置工具与 MCP 工具，按权限过滤、排序和去重 |
| `src/utils/api.ts` | `toolToAPISchema()` 把 Runtime Tool 转为模型 API Tool Schema |
| `src/query.ts` | 收集模型流中的 `tool_use`，决定是否继续下一轮 |
| `src/services/tools/toolExecution.ts` | 查找、参数解析、业务校验、Hook、权限、调用和结果映射的主执行链 |
| `src/services/tools/StreamingToolExecutor.ts` | 调度多个工具调用，控制并发并按模型给出的顺序输出结果 |
| `src/tools/*/*Tool.ts` | 各具体工具的 Schema、能力属性、执行函数和结果映射 |

## 4. 主执行链路

```mermaid
flowchart LR
    DEF[Tool 定义<br/>名称·说明·Schema·Call] --> REG[Tool Registry]
    REG --> SCHEMAS[导出 Tool Schemas]
    SCHEMAS --> MODEL[发送给模型]
    MODEL --> USE[返回 tool_use<br/>name·id·input]
    USE --> FIND[按名称查找 Tool]
    FIND --> PARSE[校验 JSON 参数结构]
    PARSE --> VALIDATE[校验参数语义]
    VALIDATE --> CALL[执行 Tool.Call]
    CALL --> MAP[映射为 tool_result]
    MAP --> LOOP[回填 Agent Loop]
    LOOP --> MODEL

    FIND -. 未找到 .-> ERROR[is_error=true]
    PARSE -. 参数错误 .-> ERROR
    VALIDATE -. 业务校验失败 .-> ERROR
    CALL -. 执行失败 .-> ERROR
    ERROR --> LOOP
```

关键点是：模型只负责提出调用意图，Runtime 负责查找、验证和执行。模型不能直接持有 Go 函数，也不能绕过确定性校验。

## 5. Tool 的两个面

### 5.1 给模型看的能力合同

模型只需要：

```text
name
description
input_schema
```

例如：

```json
{
  "name": "jira.get_issue",
  "description": "根据工单号读取工单内容",
  "input_schema": {
    "type": "object",
    "properties": {
      "issue_key": {"type": "string"}
    },
    "required": ["issue_key"]
  }
}
```

这只是能力说明，不包含执行代码。

### 5.2 给 Runtime 用的执行合同

Runtime 还需要：

```text
Validate(input)
Call(ctx, input)
```

Claude Code 的真实 `Tool` 还包含只读性、破坏性、并发安全、权限检查、进度、结果大小和 UI 渲染等大量能力。本阶段不照搬这些字段，只保留闭环必需部分。

## 6. 源码中的确定性执行顺序

`runToolUse()` 和 `checkPermissionsAndCallTool()` 展示了真实顺序：

1. `findToolByName()` 按主名称或别名查找工具；
2. 找不到工具时生成带原 `tool_use_id` 的错误 `tool_result`；
3. 使用 Zod `safeParse()` 校验输入结构与类型；
4. 调用工具自己的 `validateInput()` 校验路径存在等业务条件；
5. 运行 PreToolUse Hook；
6. 做权限决策；
7. 调用 `tool.call()`；
8. 使用 `mapToolResultToToolResultBlockParam()` 转为模型可读结果；
9. 把结果作为 User Message 回填给模型。

本阶段只实现其中的 1、2、3、4、7、8、9。Hook 与权限是第 06 阶段的内容。

## 7. 为什么工具失败不应默认结束 Agent Loop

Claude Code 对“工具不存在、输入不合法、工具执行抛错”通常生成：

```json
{
  "type": "tool_result",
  "tool_use_id": "call-001",
  "is_error": true,
  "content": "InputValidationError: issue_key is required"
}
```

然后让模型看到错误并决定：

- 修正参数后重试；
- 换一个工具；
- 根据已有证据给出有限结论；
- 明确说明缺少信息。

只有 Context 取消、Runtime 自身损坏等无法交给模型恢复的问题，才应该把 Go `error` 返回给 Runner 并结束整次运行。

这会修正阶段 02 的最简行为：当时任意工具错误都会终止；阶段 04 后，可恢复的工具错误应成为 `IsError=true` 的 Tool Result。

## 8. Registry 为什么是必要的

当前 POC 有两份容易漂移的配置：

- `main.go` 中的 `AnthropicModel.Tools` 告诉模型工具长什么样；
- `FakeToolExecutor.Execute()` 实际执行工具。

如果名称或参数结构只改一边，会出现：

- 模型能看到工具，但 Runtime 找不到；
- Runtime 有工具，但模型根本不知道；
- Schema 说参数叫 `issue_key`，实现却读取另一个字段。

Registry 应成为单一事实源：注册一次 Tool，同时向 Model Adapter 导出 Schema，向 Runner 提供执行能力。

## 9. 最小 Go 设计

### 9.1 中立的 Tool Definition

Tool Schema 属于工具能力，不属于 Anthropic，因此从 `internal/model` 移到 `internal/tool`：

```go
type Definition struct {
    Name        string
    Description string
    InputSchema json.RawMessage
}
```

Model Adapter 只负责把 `[]tool.Definition` 转成 Anthropic JSON。

### 9.2 Tool 接口

```go
type Tool interface {
    Definition() Definition
    Validate(input json.RawMessage) error
    Call(ctx context.Context, input json.RawMessage) (string, error)
}
```

`Validate()` 是确定性的输入校验；`Call()` 才执行真实能力。

### 9.3 Registry

```go
type Registry struct {
    tools map[string]Tool
}
```

最小方法：

```text
NewRegistry()
Register(tool) error
Find(name) (Tool, bool)
Definitions() []Definition
Execute(ctx, toolUse) (toolResult, error)
```

约束：

- 拒绝 nil Tool；
- 拒绝空名称；
- 拒绝重复名称；
- Definitions 按名称排序，保证请求稳定；
- 未知工具、参数错误、工具业务失败转换成 `IsError=true`；
- `context.Canceled` 和 `context.DeadlineExceeded` 继续作为 Go error 返回。

### 9.4 第一个具体工具

先实现一个内存版 `jira.get_issue`：

- 输入：`{"issue_key":"TICKET-26614"}`；
- 校验：必须是合法 JSON，`issue_key` 必填且非空；
- 执行：暂时返回固定工单描述；
- 不连接真实 Jira，真实外部工具留给 MCP 阶段。

## 10. 本阶段完成后的依赖关系

```text
cmd/agent
  ├── 创建 Registry
  ├── 注册 JiraGetIssueTool
  ├── Registry.Definitions() 注入 AnthropicModel
  └── Registry 作为 Runner.ToolExecutor

internal/model
  └── 只把 tool.Definition 转换为厂商协议

internal/agent
  └── 只依赖 ToolExecutor 接口，不认识具体工具
```

## 11. 暂不实现

- 工具白名单、Hook、执行预算和取消策略：阶段 06；
- 多工具并行与有序回填：阶段 06 之后再扩展；
- MCP 工具发现与动态注册：阶段 05；
- 超大结果落盘：阶段 07；
- Tool Search 与延迟加载：待基础链路稳定后再评估；
- JSON Schema 通用校验库：最小版由具体 Tool 使用 `encoding/json` 校验；
- 真实 Jira 网络请求：避免把 Tool System 与外部协议混在同一阶段。

## 12. 源码证据

| 结论 | 证据文件 | 符号或位置 | 等级 | 备注 |
| --- | --- | --- | --- | --- |
| Tool 同时包含 Schema、执行和结果映射 | `<claude-code-root>/src/Tool.ts` | `Tool` | `[CODE]` | 真实接口还包含权限、并发、UI 等能力 |
| 工具可按主名称或别名查找 | 同上 | `toolMatchesName()`、`findToolByName()` | `[CODE]` | 最小 Go 版先不做别名 |
| `buildTool()` 为工具补安全默认值 | 同上 | `TOOL_DEFAULTS`、`buildTool()` | `[CODE]` | 说明具体工具不应重复样板代码 |
| 内置和 MCP 工具由统一池组装 | `<claude-code-root>/src/tools.ts` | `assembleToolPool()` | `[CODE]` | 过滤、稳定排序、按名称去重 |
| Tool 被转换成模型 API Schema | `<claude-code-root>/src/utils/api.ts` | `toolToAPISchema()` | `[CODE]` | Zod 或原生 JSON Schema 转 API Schema |
| 未知工具返回错误 Tool Result | `<claude-code-root>/src/services/tools/toolExecution.ts` | `runToolUse()` | `[CODE]` | 保留原 `tool_use_id` |
| 参数结构先由 Schema 解析 | 同上 | `tool.inputSchema.safeParse(input)` | `[CODE]` | 参数错误不执行工具 |
| 结构校验后再做工具业务校验 | 同上 | `tool.validateInput?.()` | `[CODE]` | 如目录是否存在 |
| 执行结果由工具自己映射 | 同上 | `tool.call()`、`mapToolResultToToolResultBlockParam()` | `[CODE]` | Runtime 不猜测各工具输出格式 |
| 并发安全工具可以并行，结果保持顺序 | `<claude-code-root>/src/services/tools/StreamingToolExecutor.ts` | `canExecuteTool()`、`processQueue()` | `[CODE]` | 本阶段刻意只做顺序执行 |
| 具体工具把定义和执行放在一起 | `<claude-code-root>/src/tools/TaskGetTool/TaskGetTool.ts` | `TaskGetTool` | `[CODE]` | `inputSchema`、`call`、结果映射同源 |

## 13. 验收标准

- 工具 Schema 和执行逻辑来自同一个 Tool 定义；
- Registry 可以注册、查找并稳定导出工具定义；
- 重复注册会失败；
- `jira.get_issue` 正常输入能返回 Tool Result；
- 未知工具、缺少 `issue_key`、工具执行失败都返回 `IsError=true`；
- 错误 Tool Result 保留模型原始 `tool_use_id`；
- 可恢复工具错误不会直接终止 Runner；
- AnthropicModel 不再手写一份与执行器分离的工具清单；
- 当前完整 Agent Loop 仍能得到最终答案；
- `go test ./...` 编译通过，按当前学习约定不新增测试文件。

## 14. 最小手写顺序

1. 在 `internal/tool/tool.go` 定义 `Definition` 和 `Tool`；
2. 在 `internal/tool/registry.go` 定义空的 `Registry`、`NewRegistry()` 和 `Register()`；
3. 补 `Find()` 与稳定排序的 `Definitions()`；
4. 实现 Registry 的 `Execute()`，让它满足 `agent.ToolExecutor`；
5. 实现内存版 `JiraGetIssueTool`；
6. 修改 AnthropicModel 从 Registry 获取 Definition；
7. 在 `main.go` 注册 Tool，并删掉重复的 FakeToolExecutor/手写 Schema；
8. 用真实模型再次跑完整闭环。

## 15. 下一步

先只手写第 1 步：`Definition` 与 `Tool` 接口。完成后再继续 Registry，避免一次引入注册、校验、执行和模型转换四种复杂度。
