# SCV Go SDK + CLI 接入 WoCA engine — 研究与设计

> 注：2026-12-11 后续重构把 Go 代码合并为单 module `github.com/projanvil/scv`。本文记录当时的设计决策；`sdk/`、`engine/`、`scvkb` 路径已不存在。当前布局见 `internal/core/`、`cmd/scv/` 与 `scv serve`。

- 日期：2026-12-11
- 基线：SCV `main @ cde41c7`（v0.14.4）、WoCA 本地 `main @ cdbee4d8`、发布模块 `woca/engine v0.2.4`
- 状态：设计定稿，已实现

---

## 1. 结论

**SCV 已有 Go workflow 与 progress 机制。缺的是 LLM 配置面、resume、批处理 workflow 的 Go 版本。**

四项事实决定方案：

1. `engine/supervisor` 已是公开 SDK façade。`RunWithDocs` 接受外部 `DocGenerator`。
2. `engine/internal/job` 已有阶段事件流。`events.jsonl` 与 `scv run` 的 NDJSON 同一契约。
3. `engine/internal/docgen` 已有 agent seam。`AgentInvoker` 只要求 `Invoke(ctx, []Message)`。
4. WoCA `engine.Complete(ctx, system, user, opts...)` 是单次模型调用。四个 option 精确对应 `provider / base_url / model / api_key`。

因此 SDK 只需写一层适配器。用户看不到任何 WoCA 类型。

---

## 2. 现状盘点

### 2.1 SCV 四层

| 层 | 位置 | 性质 |
|---|---|---|
| 技能编排 | `skills/*/SKILL.md`、`references/run.md` | LLM 驱动，8 步 bash |
| 批处理脚本 | `skills/scripts/batch_manager.py` | 纯 Python 状态机，`~/.scv/sessions/{id}.json` |
| 文档生成 | `agents/*/project-analyzer.md` + 模板 | LLM 驱动，4 份文档 |
| 结构感知 | `perception/`（perceive.py → analyzer → loader → graphmcp） | 确定性程序 |

### 2.2 已有 Go control plane（v0.14.4）

| 能力 | 位置 | 状态 |
|---|---|---|
| CLI | `engine/cmd/scv` | `run / env / repo / jobs / query` 齐备 |
| 阶段流水线 | `engine/internal/run/run.go` | checking → preparing → perceive → generating → finalizing → done |
| 事件与快照 | `engine/internal/job` | `job.json` 原子交换、`events.jsonl` fsync、崩溃标 `INTERRUPTED` |
| 嵌入 façade | `engine/supervisor` | `Run / RunWithDocs / Status / Events / Cancel / Wait / Env / Query` |
| LLM 文档生成 | `engine/internal/docgen` | command 模式 + agent 模式 |
| 进度 | `scv run` NDJSON / `jobs events --since` | 阶段级，含每文档 attempt 子事件 |

**已满足的需求**：Go 版本 workflow、progress 追踪、CLI。用户记忆中的「之前做过」即此项。

**未满足的需求**：

| 缺口 | 说明 |
|---|---|
| 四元组配置 | `config.json` 的 `llm` 段只有 `command`，或要求宿主自己注入 agent。没有 provider/baseUrl/model/apiKey。 |
| Resume | job 崩溃只标 `INTERRUPTED`，提示「run again to recover」。没有续跑。 |
| 批处理 Go 版 | `batch_manager.py` 仍是 Python，靠 LLM 调 `next/complete`。 |

### 2.3 WoCA engine 契约

发布模块 `github.com/projanvil/woca/engine v0.2.4` 可获取。核心 API：

```go
engine.Complete(ctx, system, user,
    engine.WithProvider(p), engine.WithBaseURL(u),
    engine.WithModel(m), engine.WithAPIKey(k)) (string, error)
```

`Complete` 只构建 ChatModel。无图、无工具、无权限、无 checkpoint。适合一次性文档生成。

版本差异：本地 HEAD（`cdbee4d8`）已改为显式 model 契约，且只留 `anthropic / openai` 两个 provider。发布版 v0.2.4 仍支持 `glm / deepseek`，且 `Normalize()` 会补默认 provider 与 model。SDK 自己校验四元组必填，不依赖 WoCA 的隐式推断。

### 2.4 依赖共存验证

临时 module 同时 require `scv/engine v0.14.4` + `woca/engine v0.2.4`，`go mod tidy && go build` 通过。MVS 把 `langchain-golang` 升到 v0.16.2。`messages.AI / Human / Text / RoleAI` 均在，`supervisor.AgentInvoker` 与适配器签名匹配。

---

## 3. 架构决策

### 3.1 SDK 作为独立 module

路径 `sdk/`，module `github.com/projanvil/scv/sdk`。只依赖 `scv/engine/supervisor` 公开 façade，不 import `internal/*`。

理由：

- 契合 `docs/research/2026-11-13-go-host-integration.md` §11 的「薄 SDK + 冻结契约」路线。
- WoCA 依赖不污染 `engine` module，现有 `scv` 二进制与测试零回归。
- 事件、job 快照、config 全部按冻结的文件契约读写。跨进程、跨版本可用。

开发期 `go.mod` 用 `replace github.com/projanvil/scv/engine => ../engine`。Go 会忽略依赖 module 的 replace，发布无影响。

### 3.2 屏蔽 WoCA 的接缝

```
用户 Config{Provider, BaseURL, Model, APIKey}
        │
        ▼
scvsdk.wocaInvoker  ──实现──▶ supervisor.AgentInvoker
        │                          │
        │ wocaengine.Complete      │ supervisor.RunWithDocs
        ▼                          ▼
   WoCA ChatModel          SCV run pipeline + job events
```

`wocaInvoker` 是唯一 import WoCA 的类型。公开 API 不出现 `wocaengine`、`langchain-golang`、`supervisor` 类型。

### 3.3 docgen 门的开启方式

`run.runPipeline` 里 `docgenOn := cfg.LLM != nil`。`RunWithDocs` 只覆盖执行器，不打开开关。

SDK 在内存构造 `supervisor.Config{LLM: &supervisor.LLM{Mode:"woca"}}`。**不写进 `config.json`**。

好处：原生 `scv run` 读同一份 config 仍是 structure-only，不被 SDK 破坏。

### 3.4 自定义 generator，而非 `AgentDocGenerator`

`supervisor.AgentDocGenerator` 可直接用，但 `docgen.Generator.Generate` 固定生成 4 份文档。resume 无法跳过已完成文档。

SDK 自己实现 `knowledgeGenerator`（`run.DocGenerator`）。收益：

- 精确到每文档每 attempt 的事件。
- resume 跳过已存在文档，不重复消耗 LLM。
- 把 perceive summary 落盘到 `<analysis_dir>/.scv_perception.json`，供 resume 恢复上下文。
- 超时、重试、错误码由 SDK 掌控。

### 3.5 Resume 语义（三层，须区分）

| 层 | 有无 | 语义 |
|---|---|---|
| WoCA `Complete` | **无** | 单次模型调用，无 checkpoint、无 interrupt。LLM 调用不可续，只可跳过。 |
| WoCA `Session` | 有 | `WithThreadID` + `ResumeFromCheckpoint` 恢复权限中断。SDK 不用此形态。 |
| SCV job | 无原生 | 崩溃标 `INTERRUPTED`，提示重跑。 |
| **SDK job resume** | **新增** | 用原 `Source` + `OutputDir` 发起新 run。确定性结构阶段重跑，generator 跳过已存在文档。 |
| **SDK batch resume** | **新增** | 对齐 `batch_manager.py resume`（只读报告），并增加自动续跑 pending repos。 |

`Resume(id)` 从 `events.jsonl` 恢复 `repo_path` 与 `analysis_dir`。恢复失败返回 `ErrResumeMissingSource`，提示改用 `Run`。

进度连续性：新 job 有独立 ID 与 Seq。`Progress.ResumedFrom` 保留原 ID。`Progress` 合并磁盘上已完成的文档。

### 3.6 AST 与语言插件：SDK 不重写

AST 全在 Python `perception/analyzer`：

```
perception/analyzer/structure/langs.py         语言注册表（后缀、walk 规则）
perception/analyzer/structure/*_extractor.py   6 语言 tree-sitter 抽取器
perception/analyzer/extensions/springboot.py   Spring 扩展
```

`config.json` 的 `structure_languages` / `structure_extensions` 控制启用集合。`perceive.py` 做检测，`analyzer.py --languages` 接收「配置 ∩ 检测」结果。

`engine/internal/run/perceive.go` 已注入 `SCV_PERCEPTION_CONFIG=<cfg.Path>`。SDK 设 `supervisor.Config.Path` 指向自己的 config 文件即可，自定义 `SCV_HOME` 也生效。

runtime tarball（`make pack`）携带 analyzer 源码与 `uv.lock`、docgen 资产镜像、预编译 loader/graphmcp。SDK 不碰 AST。

SDK 只做三件事：

1. `Config.Languages` / `Config.Extensions` 透传到 `config.json`。
2. `Capabilities()` 暴露静态镜像表与校验结果。
3. `languages` 子命令列出已注册语言。

新增语言插件的路径：在 `perception/analyzer/structure/` 加 extractor + `langs.py` 注册 + `config.json` 加名字。SDK 无需改代码，只放宽 `ValidateLanguages` 白名单或接受 `known` 值。

**边界**：SDK 不做 tree-sitter 绑定，不做 Go 版 AST。理由是精度与既有 6 语言实现已验证，重写会产生第二份语义分叉。若未来要纯 Go 分析层，另立项目。

### 3.7 Key custody

- `APIKey` 支持明文、`env:VAR`、`file:/path` 三种形态。
- 落盘时明文改写为 `file:<scv-home>/.scvsdk_api_key`（0600）。config 只存引用。
- key 不进 argv、不进事件、不进 stdout。CLI 提供 `--api-key-env` 优先。
- `supervisor` 侧的 `SCV_DOC` 等环境变量契约不变。

---

## 4. 公开 API

```go
package scvsdk

type Config struct {
    Provider, BaseURL, Model, APIKey string
    ScvHome, Lang                    string
    TimeoutS, Retry, MaxTokens       int
    Temperature                      float64
    Languages, Extensions            []string
}

func New(ctx context.Context, cfg Config) (*Client, error)
func LoadConfig(path, scvHome string) (Config, error)

func (c *Client) Configure(cfg Config) error
func (c *Client) Capabilities(ctx context.Context) (*Capabilities, error)

func (c *Client) Run(ctx context.Context, req RunRequest) (*Workflow, error)
func (c *Client) Resume(ctx context.Context, jobID string) (*Workflow, error)
func (c *Client) Open(ctx context.Context, jobID string) (*Workflow, error)

type Workflow struct{ ... }
func (w *Workflow) JobID() string
func (w *Workflow) Status(ctx) (*Status, error)
func (w *Workflow) Events(ctx, since int) ([]Event, error)
func (w *Workflow) Progress(ctx) (*Progress, error)
func (w *Workflow) Cancel(ctx) error
func (w *Workflow) Wait(ctx) (*Result, error)

type BatchManager struct{ ... }
func (c *Client) BatchRun(ctx, sessionID string, onProgress func(BatchProgress)) (*BatchSummary, error)
```

### Progress 模型

```go
type Progress struct {
    JobID, State, Stage string
    StageIndex, StageCount, Percent int  // Percent 标注 estimated
    Documents []DocProgress             // 4 文档，含 attempt / resumed
    DoneDocs, TotalDocs int
    Degraded []string
    ResumedFrom string
    UpdatedAt time.Time
}
```

阶段粒度来自冻结契约。不伪造逐文件百分比。

---

## 5. CLI

新二进制 `scvkb`（SCV Knowledge Base），避免改动 `scv`。

```
scvkb config set   --provider --base-url --model --api-key [--api-key-env]
scvkb config show | config path
scvkb run <source>  [--resume JOB] [--progress]   # stdout NDJSON 事件
scvkb status <job> | events <job> --since N | cancel <job> | resume <job>
scvkb batch plan --config FILE | status <id> | resume <id> | run <id> | list | cleanup
scvkb languages | env | version
```

`scvkb run` 的 stdout 与 `scv run` 同为 NDJSON。`--progress` 额外在 stderr 打印阶段与文档进度。

---

## 6. 风险与边界

| 风险 | 处理 |
|---|---|
| WoCA v0.2.4 与本地 HEAD 契约漂移 | SDK 钉 v0.2.4；自校验四元组；provider 白名单只作提示不硬拦 |
| `langchain-golang` 升到 v0.16.2 | 已验证 `scv/engine v0.14.4` 编译通过；SDK 只用 `messages` 稳定 API |
| resume 重跑结构阶段浪费时间 | 结构阶段无 LLM；文档跳过才是成本大头。文档写明语义 |
| 自定义 `SCV_HOME` 下 perceive 读错 config | 设 `supervisor.Config.Path`；pipeline 已注入 `SCV_PERCEPTION_CONFIG` |
| 语言表静态镜像滞后 | `ValidateLanguages` 只告警未知值，不拒绝；runtime 为准 |
| 明文 key 落盘 | 自动转 `file:` ref + 0600；支持 `env:` ref |

**不做**：Go 版 tree-sitter、WoCA `Session` checkpoint resume、跨进程 SSE 服务、embedding 语义检索。

---

## 7. 交付清单

| 文件 | 内容 |
|---|---|
| `sdk/` | 独立 module，SDK 包 + 单测 |
| `sdk/cmd/scvkb/` | CLI |
| `sdk/README.md` | 安装、配置、API、契约 |
| `docs/research/2026-12-11-scv-woca-sdk-design.md` | 本文 |
