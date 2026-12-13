# SCV core SDK (`internal/core/sdk`)

SCV 知识库生成的 Go SDK 与 CLI。底层模型来自 WoCA engine，SDK 屏蔽其全部细节。

> 布局已合并（2026-12-11）。全仓是单 module `github.com/projanvil/scv`。
> 核心库在 `internal/core/`，命令在 `cmd/scv/`，`scv serve` 提供 HTTP 接口。
> 本包位于 `internal/`，不再单独发布，仓外无法 import。

## 1. 定位

SDK 只暴露四元组配置与 workflow：

```
Config{Provider, BaseURL, Model, APIKey} → Client.Run → Workflow.Progress
```

公开 API 不出现 `wocaengine`、`langchain-golang`、`supervisor` 类型。

**已有能力直接复用，不重写**：

| 能力 | 来源 |
|---|---|
| 阶段流水线 | `internal/core/run` |
| 事件与快照 | `internal/core/job` 的 `job.json` / `events.jsonl` |
| 嵌入 façade | `internal/core/supervisor` |
| AST 与语言插件 | 优先使用 `perception/dist/scv-perception`；旧版回退到 Python + tree-sitter |

`docs/research/2026-12-11-scv-woca-sdk-design.md` 记录研究与设计决策。

## 2. 构建

Go ≥ 1.26（本模块 `go 1.27.2`）。

```bash
make test          # 单测 + hermetic pipeline 测试
make race          # 竞态检测
make build         # 编译整个 module 与 scv
make smoke         # .env 驱动的冒烟测试；SCV_HOME 指到 /tmp

cd sdk && go build -o /usr/local/bin/scv ./cmd/scv
```

依赖：

- 单 module `github.com/projanvil/scv`（`internal/core/supervisor` 为内部 façade）
- `github.com/projanvil/woca/engine v0.2.4`（`engine.Complete`）
- `github.com/projanvil/langchain-golang v0.16.2`（MVS 统一版本）
- `github.com/spf13/cobra v1.10.2`

单 module，无 `replace`，无 `go.work`。

## 3. 快速开始

```bash
# 1. 写配置。key 用 env 引用，不进 argv、不进 config.json 明文。
export SCV_WOCA_API_KEY='sk-...'
scv model set \
  --provider openai \
  --base-url https://gw.example.com/v1 \
  --model gpt-4o \
  --api-key-env SCV_WOCA_API_KEY \
  --lang en

# 2. 生成知识库。stdout 是冻结的 NDJSON 事件流。
scv run ~/code/myproject --project myproject --progress

# 3. 查进度与历史事件。只读命令不需要 API key。
scv status <job-id> --progress
scv events <job-id> --since 0
scv jobs list

# 4. 续跑失败或中断的 job。
scv resume <job-id> --progress
```

`scv run` 的 stdout 与 `scv run` 同一契约。人读诊断走 stderr。

退出码：`0` done/skipped、`1` 失败、`10` cancelled。

## 4. 配置

`config.json` 落在 `<scv-home>/config.json`，与 perceive.py 共用。SDK 只写 `model` 段与 `structure_*` 顶层键，其他键保留。

```json
{
  "model": {
    "provider": "openai",
    "base_url": "https://gw.example.com/v1",
    "model": "gpt-4o",
    "api_key": "env:SCV_WOCA_API_KEY",
    "lang": "en",
    "timeout_s": 600,
    "retry": 1,
    "max_tokens": 8192,
    "skill_mode": "complete",
    "skill_root": "",
    "skill_source": "",
    "max_turns": 8
  },
  "structure_languages": ["java", "python", "javascript", "typescript", "go", "rust"],
  "structure_extensions": ["springboot"]
}
```

解析顺序：CLI flag > `SCV_WOCA_*` env > 文件 > 默认值。

环境变量：`SCV_HOME`、`SCV_WOCA_PROVIDER`、`SCV_WOCA_BASE_URL`、`SCV_WOCA_MODEL`、`SCV_WOCA_API_KEY`、`SCV_WOCA_LANG`、`SCV_WOCA_SKILL_MODE`、`SCV_WOCA_SKILL_ROOT`、`SCV_WOCA_SKILL_SOURCE`、`SCV_WOCA_MAX_TURNS`。

### API key

| 形态 | 行为 |
|---|---|
| 明文 | 只存在内存。`model set` 写入 `.scv_api_key`（0600），config 存 `file:` 引用 |
| `env:VAR` | 运行时从环境读取 |
| `file:/path` | 运行时读文件并 trim |

key 不进 argv、不进事件、不进 stdout。优先用 `--api-key-env`。

### Skill lane（engine v0.4.0）

`skill_mode` 选模型通道。`complete` 是默认通道：`engine.Complete` 一次裸模型调用，模板放 user message，无工具。

离线包从 `$SCV_HOME/perception/docgen/{en,zh-cn}` 读取模板，无需在线下载。`Capabilities.native_analyzer` 给出检测到的原生程序路径；原生模式不要求 Python 或 uv，`python3` 和 `uv` 仅反映工具是否存在。

四份文档共用 `structure.json` 的文件、类型、方法和 Bean 骨架，以及同目录 `structure.vg` 的关系样本。旧版无节点时保留摘要；缺少可选快照时只使用 JSON 和源码，损坏的快照会报错。模型会收到最多 6 个仓库内源码文件的开头（每个最多 1 KiB），并非完整代码；使用远程模型前请确认允许发送这些内容。`session` 还可按需用 `Read` 核对源码。

`session` 通道用 `engine.NewSession` 和 `WithConfigRoot`。`Skill` 加载对应语言的 `scv`，`Read` 核对文本。当同目录 VG 与 JSON 节点校验一致时，宿主把该快照绑定到只读工具 `ReadVG()`，不再把图关系直接拼进提示词。工具不接受路径或查询语句，返回最多 100 条关系的有界样本。每次生成尝试都必须成功读图，否则按文档失败重试，不会写入该次回答；无快照时不注册该工具。`knowledgeGenerator` 管理四篇文档、进度与续跑，已跳过的文档不重复调用。

SCV 把 `skills/` 整棵树 `//go:embed` 进 `scv` 二进制（`assets.go` 的 `SkillFS`）。`internal/core/kit` 负责加载与物化：`kit.Materialize` 把 `SKILL.md`、`references/`、`templates/`、`scripts/` 和 `commands/*.md` 写到 `<skill-root>/.woca/skills/scv/`。`commands/*.md` 由 SKILL.md 的 Command Parsing 表生成。woca 只读这一个目录，不用它的分层发现。

```bash
scv kit list                       # 列二进制内嵌资产与 command
scv kit materialize --root /tmp/x  # 手动物化
scv model set --skill-mode session --max-turns 8
```

`skill_source` 可选。设了就从工程目录读（工程根、`skills/<lang>` 或该目录本身），用于开发期覆盖内嵌版本。空则读内嵌版本。`skill_root` 为空时默认 `<scv-home>/woca`。`max_turns` 默认 8，要覆盖清单、Skill、Read 三阶段。

### 自定义 scv home

`SCV_HOME` 或 `--scv-home`。SDK 设 `supervisor.Config.Path`，pipeline 会注入 `SCV_PERCEPTION_CONFIG`，所以 perceive.py 读到同一份配置。

## 5. Go API

```go
package main

import (
    "context"
    "fmt"

    scvsdk "github.com/projanvil/scv/internal/core/sdk"
)

func main() {
    ctx := context.Background()
    client, err := scvsdk.New(ctx, scvsdk.Config{
        Provider: "openai",
        BaseURL:  "https://gw.example.com/v1",
        Model:    "gpt-4o",
        APIKey:   "env:SCV_WOCA_API_KEY",
        Lang:     "en",
    })
    if err != nil { panic(err) }

    w, err := client.Run(ctx, scvsdk.RunRequest{
        Source:  "~/code/myproject",
        Project: "myproject",
    })
    if err != nil { panic(err) }

    // 轮询或订阅
    p, _ := w.Progress(ctx)
    fmt.Println(p.String())

    res, err := w.Wait(ctx)
    if err != nil { panic(err) }
    fmt.Println(res.OutputDir, res.Docs)
}
```

其他入口：

```go
client.Configure(cfg)                 // 持久化配置
client.Capabilities(ctx)              // 环境、语言表、resume 能力
client.Open(ctx, jobID)                // 跨进程只读 workflow
client.Resume(ctx, jobID)              // 续跑
client.Batch()                         // Go 批处理 workflow
scvsdk.NewReadOnly(home)               // 只读 client，无需 API key
scvsdk.Languages()                    // AST 语言注册表镜像
```

`Workflow` 方法：`JobID`、`ResumedFrom`、`IsLive`、`Status`、`Events`、`Progress`、`Cancel`、`Wait`。

### Progress

```json
{
  "job_id": "j_...",
  "state": "generating",
  "stage": "generating",
  "stage_index": 7,
  "stage_count": 8,
  "percent": 28,
  "estimated": true,
  "documents": [
    {"slug":"readme","file":"README.md","state":"done","attempt":1,"resumed":false},
    {"slug":"summary","file":"SUMMARY.md","state":"running","attempt":1,"resumed":false}
  ],
  "done_docs": 1,
  "total_docs": 4
}
```

进度是阶段级估算。analyzer 是黑盒子进程，SDK 不伪造逐文件百分比。

## 6. Resume 语义

三层要分清。

| 层 | 有无 | 说明 |
|---|---|---|
| WoCA `Complete` | 无 | 单次模型调用。无 checkpoint、无 interrupt。LLM 调用不可续，只可跳过 |
| WoCA `Session` | 有 | `WithThreadID` + `ResumeFromCheckpoint`。SDK 不用此形态 |
| SCV job | 无原生 | 崩溃标 `INTERRUPTED`，提示重跑 |
| **SDK job resume** | **有** | 从事件日志恢复 `repo_path` 与 `analysis_dir`，发起新 run，跳过已存在文档 |
| **SDK batch resume** | **有** | 对齐 `batch_manager.py resume` 报告，并自动跑 pending repos |

`Resume` 会重跑确定性结构阶段。文档阶段不重复消耗 LLM。新 job 有独立 ID 与 Seq，`Progress.ResumedFrom` 保留原 ID。

`--resume <job>` 等价于 `scv resume <job>`。

## 7. 批处理 workflow

Go 版本 `skills/scripts/batch_manager.py`。状态落 `<scv-home>/sessions/<id>.json`。Python 脚本与 Go SDK 读写同一格式。

```bash
scv batch plan --config config.example.json --session s1 --batch-size 5
scv batch status s1
scv batch resume s1          # 只读报告
scv batch run s1 --progress  # 自动跑完 pending，stdout NDJSON BatchProgress
scv batch list
scv batch cleanup --older-than-days 30   # 只列候选，不删除
```

`BatchProgress` 携带每个 repo 的 `Job *Progress`。SDK 自动调 `plan/next/complete/fail`，无需 LLM 在上下文里记状态。

Go API：

```go
m := client.Batch()
sum, err := m.Run(ctx, "s1", func(p scvsdk.BatchProgress) {
    fmt.Println(p.RepoName, p.Job.Percent, p.Summary.Percent)
})
```

## 8. AST 与语言插件

**SDK 不重写 AST。** 六语言 tree-sitter 抽取器在 `perception/analyzer/structure/`，注册表是 `langs.py`。`config.json` 的 `structure_languages` / `structure_extensions` 控制启用集合。

SDK 只做三件事：

1. 透传 `Config.Languages` / `Config.Extensions` 到 `config.json`。
2. `Capabilities()` 与 `scv languages` 暴露静态镜像表与校验结果。
3. 未知语言名只告警，不拒绝（新 runtime 可能已注册）。

新增语言插件的路径：

```
perception/analyzer/structure/<lang>_extractor.py  # 加抽取器
perception/analyzer/structure/langs.py             # 注册表加一行
config.json structure_languages                   # 加名字
```

runtime tarball（`make pack`）携带 analyzer 源码与 `uv.lock`、docgen 资产镜像、预编译 loader/graphmcp。SDK 不碰这些。

`scv languages` 输出每个语言的后缀、identity root、FQN 来源与 extractor 路径。

## 9. CLI 命令

| 命令 | 说明 |
|---|---|
| `config set / show / path` | 写、读、定位配置 |
| `run <source>` | 生成 4 份文档，stdout NDJSON |
| `status <job>` | 读 job 快照；`--progress` 输出聚合进度 |
| `events <job>` | 重放事件；`--since N`、`--follow` |
| `cancel <job>` | 给 job 的进程组发 SIGTERM |
| `resume <job>` | 续跑失败/取消/中断的 job |
| `jobs list` | 列出 job 快照 |
| `batch plan / status / resume / run / list / cleanup` | 批处理 workflow |
| `languages` | 语言与扩展注册表 |
| `env` | 能力与主机环境 |
| `version` | SDK 与契约版本 |

全局 flag：`--scv-home`、`--config`、`--provider`、`--base-url`、`--model`、`--api-key`、`--api-key-env`、`--lang`、`--timeout`、`--retry`、`--max-tokens`、`--languages`、`--extensions`、`--assets-root`、`--quiet`。

`run` 的语言用全局 `--lang`；`--run-lang` 只对单次 run 生效。

## 10. 契约与产物

```
<scv-home>/
  config.json                 共享配置（model 段 + structure_*）
  .scv_api_key             明文 key 落盘位置（0600）
  jobs/<id>/job.json           job 快照（原子交换）
  jobs/<id>/events.jsonl       事件日志（fsync 追加）
  analysis/<project>/          结构产物 + 4 文档 + .scv_perception.json
  sessions/<id>.json           批处理状态
```

四份文档固定顺序：`README.md` → `SUMMARY.md` → `ARCHITECTURE.md` → `FILE_INDEX.md`。

事件 wire 值与 `scv run` 相同：`stage_started` / `stage_finished` / `stage_failed` / `degraded` / `artifact_produced` / `job_result`。SDK 的文档子事件用 `stage=generating` + `detail.doc` + `detail.attempt`。

## 11. 已知限制

- WoCA `Complete` 无 checkpoint。resume 靠跳过已完成文档，不续 LLM 调用。
- job resume 重跑结构阶段。结构阶段无 LLM，耗时来自 uv + tree-sitter。
- 语言表是静态镜像。runtime 是权威源，SDK 只做展示与校验。
- `scv batch cleanup` 只列候选，不删文件。
- 需要预装 SCV perception runtime（`make pack` 的 tarball）。`scv env` 报告缺失项。
- `Cancel` 对跨进程 job 用信号组；Windows 上退化为单进程中断。
