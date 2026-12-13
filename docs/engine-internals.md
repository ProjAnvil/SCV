# SCV engine

> 注：2026-12-11 起 `engine/` 已并入根 module。下文路径按旧布局书写：`internal/` 现为 `internal/core/`，`engine/tests` 现为 `tests`。

## Native bundles

SCV uses one pipeline for the CLI and SDK: checking → preparing → skip-check →
perception → generating → finalizing. Each transition produces a durable job
event. A native installation runs the Go Tree-sitter analyzer, then the Go
Vectra loader. Without `perception/dist/scv-perception`, SCV uses the legacy
Python runtime described below. Native failures do not trigger a Python retry.

| Variant | Compiled languages |
|---|---|
| offline-lite | Go, Java, JavaScript, TypeScript (including TSX), Python, Rust |
| offline-full | Lite plus C#, Kotlin, PHP, Ruby |

Release CI builds separate archives for Linux and macOS, each on amd64 and
arm64. Use the **release** `install.sh` (in a checkout: `scripts/install.sh`,
not the root skill installer). Choose a release containing the new archives.
Install in a fresh `SCV_HOME` rather than over a legacy symlink layout.

```bash
export SCV_HOME="$HOME/.scv-native"
# Online: explicitly download a matching complete package and its checksum.
bash install.sh --online "$TAG" full
# OR offline: transfer install.sh, the archive and its adjacent .sha256 file.
bash install.sh --offline "scv-$TAG-linux-amd64-offline-lite.tar.gz"
export PATH="$SCV_HOME/bin:$PATH"
scv env
scv languages
scv run /path/to/checkout --project demo --lang en
scv query search demo Create
scv query source demo '<key printed by search>' --root /path/to/checkout
scv query cypher demo 'MATCH (a)-[:CALLS]->(b) RETURN a.key, b.key LIMIT 10'
claude mcp add scv-graph -- "$SCV_HOME/perception/dist/graphmcp/scv-graph-mcp" -analysis-dir "$SCV_HOME/analysis"
```

The installer checks SHA-256 for integrity; obtain the installer and checksums
from a trusted source. The online mode downloads a bundle, not separate
grammars. Local analysis needs Git, but not Go, Python, uv or a network.
Keep the model unconfigured for graph-only use. For fully offline generation
configure a local LLM command or local model endpoint and use a local checkout.
`SCV_NO_DOTENV=1` disables automatic loading of a parent `.env`.

An omitted `structure_languages` uses all bundled languages for `scv run`.
An explicit allowlist (including the six-language example config) limits Full
too. Use `--languages go,python` or `--extensions springboot,fastapi` for a
single native run. Set `structure_extensions: []` in JSON to disable framework
enrichment. Use `--force` after changing variants or filters if using
`--skip-unchanged`. No model is invoked for a run without supported files.

The analyzer emits `structure.json`; the loader seals `structure.vg`.
With an LLM configured, the same bounded symbol skeleton, graph relationships
and source excerpts supplement each document prompt. The model writes
`README.md`, `SUMMARY.md`, `ARCHITECTURE.md` and `FILE_INDEX.md` directly.
Source excerpts may go to the configured model; use a local model for private
code. MCP exposes `repos`, `cypher`, node lookup, `impact` and `refresh`.
Call `refresh` after reanalysis to invalidate cached graphs. Source retrieval
is CLI-only and rejects changed files using the indexed SHA-256 and byte range.

For a local build use `bash scripts/pack.sh --offline-only`. To validate a
host-matching installation run
`SCV_NATIVE_HOME="$SCV_HOME" go test -tags native_e2e ./tests -run TestNativeBundle -count=1`.
This uses a fake model command and a real MCP stdio client exchange.

Layout of this module: `cmd/scv` (CLI), `internal/` (config, env + gate,
job, repo, run, docgen, query), `supervisor` (embedding façade),
`examples/fiber`, `tests/` (integration suite — see `tests/README.md`).

## Legacy Python runtime installation

Prerequisites on the host: **uv**, **python3** (3.9+), **git**. **Go is
optional** — see the no-Go-host story below. Everything else (tree-sitter
analyzer deps, the loader/graphmcp binaries) is carried by the runtime.

1. Unpack the runtime tarball into `~/.scv`:

   ```
   mkdir -p ~/.scv && tar -C ~/.scv -xzf perception-runtime-<ver>.tar.gz
   ```

   This installs `~/.scv/perception/` (perceive.py, analyzer, loader and
   graphmcp sources, docgen assets, and prebuilt `dist/<platform>/`
   binaries).

2. Put the platform engine binary (`scv-<ver>-<os>-<arch>`, statically
   linked, no dependencies) anywhere on PATH as `scv`.

Both artifacts come from `make pack` at the repository root
(`scripts/pack.sh`). In a repository checkout the engine also runs
straight from source: `make engine-build` (Go ≥ 1.27 needed for that, and
for `make engine-test`).

### The no-Go host (prebuilt dist)

A packed runtime carries prebuilt loader and graphmcp binaries for its
platforms under `perception/dist/<goos>-<goarch>/`. On the first `scv env`
or `scv run`, the engine selects the current platform's pair into the flat
dist layout (`dist/loader/`, `dist/graphmcp/` symlinks) and the dependency
gate accepts the prebuilts **instead of** a Go toolchain — so a host with
no Go installed gets the full chain including `structure.vg` and queries.
Only when neither a Go toolchain (≥ 1.27) nor a prebuilt loader exists does
the run degrade (query tier off, structure.json still produced).

## The `~/.scv` layout

```
~/.scv/
  config.json          engine config; the llm section enables docgen (below)
  analysis-dirs.json   registry of analysis dirs the query verbs serve
  repos/               repos entries: clones and symlinks for linked worktrees
  analysis/<project>/  per-project artifacts: structure.json, structure.vg,
                       perception.log, .scv_metadata.json, and the four
                       generated documents when docgen is configured
  jobs/<id>/           per-run records: job.json snapshot + events.jsonl
  perception/          the runtime (installed from the tarball or a checkout)
```

### config.json — the llm section

```json
{
  "llm": {
    "mode": "command",
    "command": ["claude", "-p"],
    "timeout_s": 600,
    "retry": 1
  }
}
```

With an `llm` section present, every successful structure run also
generates the four project documents (README, SUMMARY, ARCHITECTURE,
FILE_INDEX) by invoking `command` once per document; without it, runs are
structure-only (reported as a `docgen-unconfigured` degraded item).

**Key custody:** the engine never reads, stores, or logs API keys. The
command is invoked exactly as configured — document identity and context
travel via environment variables (`SCV_DOC`, `SCV_TEMPLATE`, ...), never
argv — so whatever auth the command needs stays between the host and the
command (environment references, the command's own login, ...).

### Agent-mode doc generation (embedding hosts)

A Go embedding host can generate the four documents from its own
initialized [langchain-golang](https://github.com/projanvil/langchain-golang)
agent — anything whose `Invoke(ctx, msgs)` returns messages, which
includes the `*agents.Agent` returned by both `agents.CreateAgent` and
the prebuilt `CreateReactAgent`. SCV delivers its document task (the
project-analyzer skill, the structure summary, and the per-document
template, headed with the same identity block the command mode passes
as environment variables) as the Human message of each call — one call
per document — and writes the last assistant message as the document.
The agent keeps its own model, system prompt, tools, and credentials;
SCV never sees an API key.

```go
sup, _ := supervisor.New(ctx, cfg)
agent, _ := agents.CreateAgent(model, nil)          // host's own agent
docs, _ := sup.AgentDocGenerator(agent, "en")        // adapt to a generator
handle, _ := sup.RunWithDocs(ctx, req, docs)         // overrides config llm
```

Two constraints: pass a checkpoint-free agent (a checkpointer shares
thread state across `Invoke` calls, so the four documents would pollute
each other), and prefer a tool-less one for this task (the document
payload is self-contained; tools only burn turns). `AgentDocGenerator`
honors a config `llm` section's `timeout_s`/`retry` when present and
ignores its `command`.

## Quickstart

```
scv env                                   # snapshot + dependency diagnostics
scv repo link ~/code/myproject --name myproject
scv run ~/code/myproject                  # NDJSON event stream on stdout
scv jobs list                             # recent jobs
scv jobs status <id>                      # durable snapshot of one job
scv query cypher myproject "MATCH (n) RETURN n LIMIT 5"
```

`scv run` also accepts git URLs (cloned under `~/.scv/repos`) and plain
local directories (analyzed in place). Useful flags: `--project` (name),
`--lang` (documents; default zh), `--skip-unchanged`, `--allow-degraded`,
`--force`.

## The NDJSON run contract

`scv run` stdout is one JSON object per line — the exact schema of the
job's durable `events.jsonl` — ending with the terminal `job_result` line:

```json
{"id":"19vrpx2q","seq":1,"ts":"...","type":"stage_started","stage":"checking"}
{"id":"19vrpx2q","seq":2,"ts":"...","type":"stage_finished","stage":"preparing","detail":{"source_kind":"local_git","head_commit":"..."}}
{"id":"19vrpx2q","seq":9,"ts":"...","type":"job_result","stage":"done","detail":{"analysis_dir":"...","perception_status":"ok"}}
```

Fields are snake_case (`id`, `seq`, `ts`, `type`, `stage`, `detail`,
`error` with `code`/`message`/`retryable`/`log_tail`). Human diagnostics
go to stderr (`--quiet` silences them). The same events the stream
carries are persisted under `~/.scv/jobs/<id>/events.jsonl`, so
`scv jobs events <id>` replays any run.

## Exit codes

| code | meaning |
|---|---|
| 0 | success — including degraded-but-done and skipped runs |
| 1 | generic failure (CLONE_FAILED, PULL_FAILED, ANALYZER_FAILED, DOCGEN_FAILED, FINALIZE_FAILED, query/store errors, I/O errors) |
| 2 | usage error (bad flags or arguments; cobra's own failures) |
| 3 | VERSION_INCOMPATIBLE — run refused by the version handshake |
| 4 | WORKFLOW_NOT_CANCELLABLE — `jobs cancel` on an ended job |
| 5 | WORKFLOW_LOCKED — run refused by the per-analysis-dir lock |
| 6 | NOT_FOUND — unknown job id or repos entry |
| 7 | NAME_EXISTS — repo clone/link name collision |
| 8 | PATH_NOT_FOUND — missing run source / repo link path |
| 9 | ENV_INCOMPLETE — blocking gate items at checking |
| 10 | CANCELLED — the run ended cancelled |

## Known issues

- **PATH-shared-dir filtering in the integration suite** (`engine/tests`):
  the go/uv-missing cases drop every PATH entry that can produce the tool.
  On a machine where one directory holds several tools (e.g. brew's
  `/opt/homebrew/bin` holding both `git` and `uv`), filtering for one tool
  removes the others from the rewritten PATH too — the case then exercises
  a different environment than intended. See `engine/tests/README.md`.
- **brew-uv assumption**: the uv-missing integration case hides uv via
  PATH + HOME rewriting, but discovery also probes `/opt/homebrew/bin/uv`
  as an absolute fallback. On a machine with uv installed there the case
  cannot be produced and skips. Removing the assumption needs an
  engine-side env seam (e.g. a test-only discovery override).
- **Second Ctrl-C is swallowed**: `scv run` relays the first SIGINT/SIGTERM
  to an orderly pipeline unwind (perceive subtree killed, CANCELLED result
  recorded). The relay is single-shot: a second Ctrl-C during the unwind is
  buffered and not acted on, so a stuck unwind must be ended with SIGKILL.
- **Supervisor side effect on the host process group**: every run pipeline
  calls `SetProcessGroup` (its own pgid, so `jobs cancel` can signal the
  run tree). In-process — a run started through the `supervisor` package —
  that re-parents the **embedding host's own process group**: the host
  leaves its original group and any external group-signal semantics
  targeting the host's old group no longer reach it.

## Development

```
make engine-test              # unit tests: -race + >=80% coverage gate
make engine-test-integration  # real scv + perceive.py over fixtures
make pack                     # release artifacts (tarball + binaries)
```

The integration suite's machine prerequisites and fixture inventory are
documented in `engine/tests/README.md`.
