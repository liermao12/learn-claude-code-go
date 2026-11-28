# Claude Code Agent Harness 架构总览

> 状态：源码已验证，尚未进行 Go 行为 POC  
> 源码快照：本地 `claude-code-analysis/src`  
> 范围限制：本文分析客户端 Harness，不推断 Claude 模型或服务端内部实现。
> sl-markdown: https://markdown.inshopline.com/docs/4af445325b6207c373c4b056e23a696a

## 1. 本阶段要回答的问题

1. Claude Code CLI 与 Agent Harness 是什么关系？
2. 一次用户请求从入口到最终答案经过哪些角色？
3. 模型、工具、权限、上下文和持久化分别由谁负责？
4. 哪些能力应该进入我们的 Go 核心，哪些属于外围产品能力？

## 2. 一句话结论

Claude Code CLI 只是入口和交互界面；真正的 Harness 是由查询循环、模型接入、工具编排、权限控制、上下文管理和会话持久化共同组成的运行系统。模型负责提出下一步，Runtime 负责校验和执行，并把结果重新交给模型，直到正常完成或被确定性终止条件停止。

## 3. 核心摘要

<div style="display:grid;grid-template-columns:repeat(3,minmax(0,1fr));gap:12px;margin:16px 0 24px 0;">
  <div style="padding:16px;border:1px solid #b7cdf7;border-radius:10px;background:#f4f8ff;">
    <div style="font-size:18px;font-weight:700;color:#2457a6;">模型负责决策</div>
    <div style="margin-top:8px;color:#41546f;">根据上下文决定直接回答，还是发起结构化 Tool Call。</div>
  </div>
  <div style="padding:16px;border:1px solid #a8dfba;border-radius:10px;background:#f2fbf5;">
    <div style="font-size:18px;font-weight:700;color:#24733d;">Runtime 负责执行</div>
    <div style="margin-top:8px;color:#41546f;">校验权限与预算，执行工具，将结果重新写回上下文。</div>
  </div>
  <div style="padding:16px;border:1px solid #e9c995;border-radius:10px;background:#fff9ef;">
    <div style="font-size:18px;font-weight:700;color:#8a5a17;">事件负责留痕</div>
    <div style="margin-top:8px;color:#41546f;">每一步产生事件，供会话恢复、轨迹展示、审计和评估使用。</div>
  </div>
</div>

> **核心循环：** 模型决定下一步 → Runtime 执行工具 → 工具结果写回上下文 → 再次调用模型，直到得到最终答案或命中终止条件。

## 4. 角色与边界

| 角色 | 核心职责 | 主要源码证据 | 是否属于 Go 最小核心 |
| --- | --- | --- | --- |
| CLI / TUI | 参数解析、运行模式分流、用户输入和展示 | `src/entrypoints/cli.tsx`、`src/main.tsx`、`src/screens/REPL.tsx` | 否，先用简单命令行替代 |
| Bootstrap | 初始化配置、工作目录、信任和运行参数 | `src/entrypoints/init.ts`、`src/setup.ts` | 部分 |
| Query / Agent Core | 反复调用模型、识别工具请求、处理压缩和停止 | `src/query.ts`、`src/QueryEngine.ts` | 是 |
| Model Adapter | 调用模型 API、处理流式消息和重试 | `src/services/api/claude.ts`、`src/QueryEngine.ts` | 是，但先用 Fake Model |
| Context Manager | 组装系统、用户、工作区和历史上下文 | `src/context.ts`、`src/utils/queryContext.ts` | 是 |
| Tool Registry | 统一组织内置工具和 MCP 工具 | `src/tools.ts`、`src/Tool.ts` | 是 |
| Tool Orchestrator | 参数校验、串并行调度、执行和结果回填 | `src/services/tools/toolOrchestration.ts`、`src/services/tools/StreamingToolExecutor.ts` | 是 |
| Permission / Policy | 工具调用前执行规则和授权判断 | `src/utils/permissions/permissionSetup.ts`、`src/Tool.ts` | 是 |
| MCP Client | 连接 MCP Server，将远程能力映射为 Tool | `src/services/mcp/client.ts`、`src/tools/MCPTool/` | 第二阶段接入 |
| Compact / Artifact | 控制上下文体积，处理大结果和压缩边界 | `src/services/compact/`、`src/utils/toolResultStorage.ts` | 是，后置实现 |
| Session / Transcript | 追加保存轨迹，支持恢复和审计 | `src/utils/sessionStorage.ts` | 是，后置实现 |
| Event / UI State | 将中间过程提供给界面、SDK 和观测系统 | `src/QueryEngine.ts`、`src/state/` | 是，核心只定义事件，不实现复杂 UI |
| Skill / Memory | 按需提供任务规则和可复用知识 | `src/skills/`、`src/memdir/`、`src/services/SessionMemory/` | 是，但必须与会话上下文分开 |
| Remote / Swarm / Plugin | 远程控制、多 Agent、插件等产品扩展 | `src/bridge/`、`src/utils/swarm/`、`src/plugins/` | 否 |

### 4.1 角色包含关系

```mermaid
flowchart LR
    USER[调用方 / 用户]

    subgraph PRODUCT[产品与接入层]
        CLI[CLI / TUI]
        SDK[Headless / SDK]
    end

    subgraph RUNTIME[Agent Runtime]
        LOOP[Query / Agent Loop]
        CTX[Context Manager]
        REG[Tool Registry]
        ORCH[Tool Orchestrator]
        POLICY[Permission / Budget / Cancel]
        COMPACT[Compact / Artifact]
        EVENT[Session / Transcript / Event]
        SKILL[Skill / Memory]

        LOOP --> CTX
        LOOP --> ORCH
        REG --> ORCH
        ORCH --> POLICY
        CTX --> COMPACT
        SKILL --> CTX
        LOOP -. 每一步留痕 .-> EVENT
        ORCH -. 工具事件 .-> EVENT
    end

    subgraph EXTERNAL[外部能力]
        MODEL[Model API]
        BUILTIN[Built-in Tools]
        MCP[MCP Servers]
    end

    USER --> CLI
    USER --> SDK
    CLI --> LOOP
    SDK --> LOOP
    LOOP <--> MODEL
    ORCH --> BUILTIN
    ORCH --> MCP

    classDef product fill:#eef4ff,stroke:#5486d9,color:#17345f;
    classDef runtime fill:#effaf2,stroke:#55a96b,color:#173f24;
    classDef external fill:#fff7e9,stroke:#d39a43,color:#5b3a0b;
    class CLI,SDK product;
    class LOOP,CTX,REG,ORCH,POLICY,COMPACT,EVENT,SKILL runtime;
    class MODEL,BUILTIN,MCP external;
```

图中的大框就是部署或代码职责边界：CLI、SDK 是接入形态；Agent Runtime 是核心执行系统；模型与工具是外部依赖。Skill、上下文、权限和会话都属于 Runtime 的组成能力，不是独立 Agent。

## 5. 一次请求的执行时序

```mermaid
sequenceDiagram
    autonumber
    actor U as 用户
    participant UI as CLI / SDK
    participant L as Agent Loop
    participant C as Context Manager
    participant M as Model API
    participant O as Tool Orchestrator
    participant P as Permission Policy
    participant T as Built-in / MCP Tool
    participant E as Session / Event

    rect rgb(238, 244, 255)
        U->>UI: 提交任务
        UI->>L: 用户消息 + 运行配置
        L->>E: 记录任务开始
    end

    loop 直到最终答案或命中终止条件
        rect rgb(239, 250, 242)
            L->>C: 组装有限工作上下文
            C-->>L: system + history + runtime context
            L->>M: messages + tool schemas
            M-->>L: 文本或 Tool Call
            L->>E: 记录模型事件
        end

        alt 模型请求工具
            L->>O: 结构化 Tool Call
            O->>P: 检查工具、参数、路径与预算
            alt 允许执行
                P-->>O: allow
                O->>T: execute(input)
                T-->>O: result / error
                O-->>L: 标准化 Tool Result
                L->>E: 记录工具事件
                Note over L,C: Tool Result 进入下一轮上下文
            else 拒绝或需要确认
                P-->>O: deny / ask
                O-->>L: 标准化拒绝结果
            end
        else 模型给出最终回答
            L->>E: 记录最终结果
            L-->>UI: 最终回答
            UI-->>U: 展示结果
        end
    end
```

两张图共同强调以下边界：

- 模型不会直接执行工具；它只生成结构化 Tool Call。
- Runtime 不应只听模型决定是否继续；权限、预算、取消和失败属于确定性控制。
- 模型上下文是有限工作集，Session / Event 才是用于恢复和展示的完整轨迹。

## 6. 源码证据

| 结论 | 证据 | 证据等级 |
| --- | --- | --- |
| `cli.tsx` 优先处理快速路径，再动态加载完整主程序 | `<claude-code-root>/src/entrypoints/cli.tsx` 的 `main()` | `[CODE]` |
| `main.tsx` 负责模型、MCP、工具、Skill、权限和会话等启动编排 | `<claude-code-root>/src/main.tsx` 的 import 与 `main()` 主路径 | `[CODE]` |
| 查询层是一个持续循环，而不是单次 API 请求 | `<claude-code-root>/src/query.ts` 的 `query()`、`queryLoop()` 和 `while (true)` | `[CODE]` |
| 工具执行与循环分离，支持独立的串并行编排 | `<claude-code-root>/src/services/tools/toolOrchestration.ts` 的 `runTools()` | `[CODE]` |
| 工具上下文包含权限、取消控制器、预算和 MCP 连接 | `<claude-code-root>/src/Tool.ts` 的 `ToolUseContext` | `[CODE]` |
| 系统上下文和用户上下文被独立构造并缓存 | `<claude-code-root>/src/context.ts` 的 `getSystemContext()`、`getUserContext()` | `[CODE]` |
| Transcript 使用追加写入并保存压缩边界等元数据 | `<claude-code-root>/src/utils/sessionStorage.ts` 的 `appendEntry()` 及相关注释 | `[CODE]` |
| CLI、查询内核、工具/权限、持久化和扩展层构成分层 Harness | 上述文件之间的调用关系 | `[ANALYSIS]` |

## 7. 核心设计原则

### 7.1 模型负责决策，Runtime 负责执行

模型根据上下文决定回答或请求工具；Runtime 负责参数校验、权限、预算、执行、错误标准化和结果回填。这样可以保留 Agent 的探索能力，同时把安全和资源控制放在确定性代码里。

### 7.2 执行内核不应依赖界面

Claude Code 同一套核心可以服务交互式 REPL、Headless/SDK 和其他运行模式。我们的 Go 版本也应让 Agent Loop 只依赖接口，而不依赖 Web、SSE 或某个数据库。

### 7.3 工作上下文与完整轨迹分离

模型上下文受窗口限制，需要裁剪和压缩；完整轨迹用于恢复、审计和展示，不应因 Compact 被一起删除。这也是后续设计 Session Store 和 Event Store 时的重要边界。

### 7.4 先定义统一协议，再接具体实现

内置工具与 MCP 工具最终进入统一工具抽象；模型厂商也应该通过 Model Adapter 隔离。这样替换 Claude、Codex 或 DeepSeek 时，不需要重写 Agent Loop。

## 8. 对交易工单 Agent 的映射

| Claude Code 角色 | 交易工单 Agent 中的对应职责 |
| --- | --- |
| User Input | OJML 工单号和诊断要求 |
| Skill / Context | `trade-ticket-triage` 规则、领域知识和当前工单材料 |
| Agent Loop | 一排到底的多轮取证过程 |
| Tool / MCP | Jira、订单、日志、知识库和源码查询 |
| Permission / Budget | 只读白名单、调用次数、总耗时和成本上限 |
| Artifact Store | 超大日志、附件和查询结果落盘 |
| Session / Event | Workbench 展示的完整诊断轨迹 |
| Final Answer | 结构化结论、证据、风险和待人工确认项 |

## 9. Go 最小架构

第一版只保留下面的依赖方向：

```text
cmd/agent
   -> internal/agent       Agent Loop
      -> internal/model    模型接口
      -> internal/tool     工具目录与执行
      -> internal/context  工作上下文
      -> internal/event    运行事件
      -> internal/session  可选持久化
```

实施顺序不是直接写循环，而是先定义 Message 和 Runtime Event。否则后面模型流、工具结果、SSE 和会话存储会反复修改同一批结构。

## 10. 暂不实现

- React/Ink 终端界面；
- 远程控制、后台守护和多 Agent；
- 插件市场与热更新；
- 真实 Claude API 与 Sage MCP；
- 完整权限交互界面；
- 生产级数据库和多 Pod 恢复。

这些能力不会帮助我们验证 Agent Loop 的核心机制，过早实现会掩盖真正的架构问题。

## 11. 下一步

进入阶段 01：Message / Event Model。先研究 Claude Code 如何区分用户消息、助手消息、工具请求、工具结果、进度事件和持久化记录，再用 Go 定义最小稳定协议和回放测试。
