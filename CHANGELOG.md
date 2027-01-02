# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [v0.15.3] - 2027-01-02

### Changed

- WoCA engine upgraded v0.5.5 → v0.5.7 (`github.com/projanvil/woca/engine`).
  `langchain-golang` stays at v0.21.0. `v0.5.6` adds the workflows authoring
  skill, its assembly gate and the `WorkflowRun` shell class; `v0.5.7` fixes
  static extras being dropped on a tool refresh and makes dependent assemblies
  follow settings rebuilds.
- The calls SCV makes kept their signatures: `engine.Complete` and the
  engine-derived `woca_providers` list are unchanged in v0.5.7. The new tool
  and skill gate on `workflows.enabled`, which defaults to off. No host-side
  SDK adaptation was required.
- `internal/core/sdk/README.md`, `README.md` and `docs/README_CN.md` name the
  pinned versions.

### Verification

- `go build ./...`, `go vet ./...` and `go test ./... -count=1` pass with the
  upgraded module. `go mod tidy -diff` is clean.

## [v0.15.2] - 2027-01-01

### Changed

- WoCA engine upgraded v0.4.8 → v0.5.5 (`github.com/projanvil/woca/engine`),
  carrying `langchain-golang` v0.19.2 → v0.21.0. The calls SCV makes kept their
  signatures: `engine.Complete` and the engine-derived `woca_providers` list are
  unchanged in v0.5.5. No host-side SDK adaptation was required.
- The engine's new interactive-app and workflow planes are gated by settings
  that default to off. The presentation contract changes the engine's prompt
  text but not the single-shot completion path SCV uses.
- `internal/core/sdk/README.md`, `README.md` and `docs/README_CN.md` name the
  pinned versions.

### Verification

- `go build ./...`, `go vet ./...` and `go test ./... -count=1` pass with the
  upgraded modules. `go mod tidy` produces no further changes.

## [v0.15.1] - 2026-12-24

### Changed

- WoCA engine upgraded v0.4.1 → v0.4.8 (`github.com/projanvil/woca/engine`),
  carrying `langchain-golang` v0.16.2 → v0.19.2. The calls SCV makes kept
  their signatures. In session mode the provider stream must end with a
  finish signal: a reply cut off mid-flight fails the document instead of
  ending as complete text. Complete mode sends one non-streaming request,
  so this check does not apply there.

### Fixed

- `Capabilities.woca_providers` is read from the engine instead of a local
  copy, and lists `anthropic` and `openai` only. The previous list also
  advertised `glm` and `deepseek`, which the pinned engine did not build.
  Vendor gateways are reached with the standard provider and a `base_url`,
  which already worked.

## [v0.15.0] - 2026-12-13

SCV now builds one repository graph for documentation and interactive queries.
The native bundles run without a Python or Go installation. A model is
required for document generation, not for graph construction or queries.

### Breaking changes

- The Go module moved from `github.com/projanvil/scv/engine` to
  `github.com/projanvil/scv`. Build `./cmd/scv` from the repository root.
  The former public `engine/supervisor` package is now internal. External
  callers should use the CLI or HTTP service, or remain on `engine/v0.14.4`
  until they migrate. New releases use root `v*` tags only.

### Added

- Native Go Tree-sitter analysis for Go, Java, JavaScript, TypeScript/TSX,
  Python and Rust in Lite. Full adds C#, Kotlin, PHP and Ruby.
- Spring Boot bean and injection discovery, dependency cycle grading,
  FastAPI route extraction and same-package Go method-set matching.
- Online installation and eight offline archives with SHA-256 sidecars
  for macOS and Linux on amd64 and arm64.
- `scv query search` and `scv query source` for symbol lookup and source
  retrieval with file digest verification.
- Embedded English and Simplified Chinese skills, batch execution, and
  `scv serve` for job management, progress and event streaming.
- `make eval-readvg` for bilingual Smelt checks against a real snapshot.

### Changed

- Each repository is parsed before documentation starts. The loader saves
  `structure.vg` beside `structure.json` in the project's analysis directory.
  CLI queries, graph MCP and document generation use the same snapshot.
- Complete mode includes bounded structure, source and graph samples.
  In session mode, every new document requires a successful read-only
  `ReadVG()` call when a validated graph is available.

### Removed

- The external skeleton indexer, its installation instructions, shell
  commands and `deep_analysis_enabled` configuration switch. Remove the
  obsolete key from existing configurations. Use `structure_analysis_enabled`
  to control structural analysis.

### Fixed

- MCP `refresh` invalidates snapshots replaced under the same repository
  name, including loads in progress when the refresh begins.
- Native installations no longer require Python or uv at startup.
- Session skills follow the requested document language.

### Upgrade notes

- Install into a fresh `SCV_HOME`. Use the release installer, not the
  repository-root skill installer. Omit `structure_languages` to enable
  every language compiled into the selected bundle.
- Existing Python installations remain supported. A failing native analyzer
  does not silently retry through Python.
- Static relationships can be incomplete. Session mode needs a model
  capable of multi-turn tool calls; a successful routing probe alone does
  not guarantee that the model can finish all four documents.

[Installation and migration guide](https://github.com/ProjAnvil/SCV/blob/v0.15.0/docs/engine-internals.md#native-bundles) · [Full changelog](https://github.com/ProjAnvil/SCV/compare/v0.14.4...v0.15.0)

## [v0.14.4] - 2026-11-15

### Fixed
- **`EventError` façade alias** (companion to v0.14.2/v0.14.3): the error payload of failed events lives in an internal package, so hosts could read inferred values but not script failure events in handle fakes. Re-exported as `supervisor.EventError`, completing the nameable event vocabulary alongside `Event`.

## [v0.14.3] - 2026-11-15

### Fixed
- **`RunResult` façade alias** (companion to v0.14.2): `JobHandle.Wait` returns `*run.RunResult` from an internal package, so embedding hosts could consume an inferred value but never name the type — blocking host-side test fakes of the handle. Re-exported as `supervisor.RunResult`, completing the nameable embedding surface.

## [v0.14.2] - 2026-11-15

### Fixed
- **Façade type re-exports in `engine/supervisor`**: the v0.14.1 embedding API was uncallable from external modules — `New(ctx, cfg config.Config)` and `RunWithDocs(ctx, req run.RunRequest, docs run.DocGenerator)` traffic in types defined under `engine/internal/`, which Go's internal-package visibility forbids outside the module, so a host could neither import the packages nor construct argument values (only `AgentInvoker` was aliased out). The supervisor package now re-exports `Config`, `LLM`, `RunRequest`, `DocGenerator`, and `Event` as type aliases, making the documented embedding surface constructible and nameable by hosts. Pure alias addition: no behavior change, verified by an external probe module (construct `supervisor.Config{LLM: &supervisor.LLM{...}}`, call `AgentDocGenerator`) and the full engine test suite.

## [v0.14.1] - 2026-11-15

### Added
- **Agent-mode doc generation for embedding hosts** (`engine/supervisor`): `supervisor.AgentDocGenerator` adapts a host-initialized langchain-golang agent into a `run.DocGenerator` (the `*agents.Agent` returned by `agents.CreateAgent` and the prebuilt `CreateReactAgent` satisfies `supervisor.AgentInvoker` structurally), and `supervisor.RunWithDocs` runs a pipeline with the injected generator, overriding the config `llm` wiring. The document task — the project-analyzer skill, the structure summary, and the per-document template under an identity header mirroring the command-mode environment contract — is delivered as the Human message of one `Invoke` call per document (readme → summary → architecture → file_index); the last assistant message becomes the document. Model, system prompt, tools, and credentials stay inside the host's agent: the engine never sees an API key. Events, per-doc sub-events, retry, and the `DOCGEN_FAILED`/`STAGE_TIMEOUT` failure mapping are identical to command mode; a config `llm` section's `timeout_s`/`retry` carry over while its `command` is ignored. Constraints (engine README): checkpoint-free agents only — a checkpointer shares thread state across calls — and tool-less agents preferred. New dependency: `github.com/projanvil/langchain-golang v0.13.0` (only `core/messages` is imported).

### Fixed
- **CI test isolation on shared-PATH runners** (23c9a0a): the engine integration suite's tool masking switched from filtering whole PATH directories (which also hid `/usr/bin/git` alongside `/usr/bin/go` on GitHub runners) to `maskedPATH` shim directories that keep the tools each test needs as symlinks in a single-directory PATH; `TestRunSmokeRealDiscovery` no longer assumes `/usr/bin` lacks go. The perception CI job now installs Go (the full-chain tests need the loader/vg tier).
- **Release workflow pushes the `engine/<tag>` subdirectory tag in lockstep** (cf6bbd1): the Go engine is a subdirectory module, so `go get github.com/projanvil/scv/engine` resolves semantic versions only through `engine/vX.Y.Z` tags; every `v*` release now creates and pushes the matching `engine/` tag at the same commit (idempotent — an existing tag is skipped), starting from this release (`engine/v0.14.1`).

## [v0.14.0] - 2026-11-14

### Added
- **SCV engine v1 — Go control plane over the perception toolchain** (`engine/`, module `github.com/projanvil/scv/engine`): a one-shot `scv` CLI that drives `perceive.py` with durable job records, replacing ad-hoc perception invocations for hosts that need machine-readable progress.
  - **`scv run <source>`** — the full pipeline (checking → preparing → skip-check → perceive → generating → finalizing) over a git URL (cloned), a local git worktree (linked), or a local directory (analyzed in place); **`scv jobs list/status/events/cancel`** — job inspection and external cancellation through the recorded process group; **`scv repo clone/link/pull/list/remove`** — repos-entry management under `~/.scv/repos`; **`scv query cypher/node/impact`** — vectra queries over every registered analysis dir (`~/.scv/analysis-dirs.json`); **`scv env`** — the environment snapshot and dependency diagnostics (always exit 0)
  - **NDJSON run contract** — `scv run` stdout is one event object per line with the exact schema of the job's durable `events.jsonl` (`id/seq/ts/type/stage/detail/error`, snake_case), ending with the terminal `job_result` line; human diagnostics go to stderr and a documented exit-code table (0 ok/degraded/skipped, 2 usage, 3 version handshake, 4–10 typed run paths) maps every failure
  - **Unified dependency gate** — one checking-stage verdict (blocking vs degrading) shared by `scv run` and `scv env`: python3/git/perception-root/uv classify blocking per mode, a missing Go toolchain degrades only when the prebuilt dist loader is absent too (binary-OR-toolchain), llm-unconfigured and deep-analysis report as degrading; every missing item is listed at once with repair hints
  - **Command-mode doc generation** — a config `llm` section (`command`/`timeout_s`/`retry`) wires an external LLM command invoked once per document (readme → summary → architecture → file_index) with the §8 env-var contract (no argv values, no engine-side key custody), per-attempt events, retries, timeout group-kill, and typed `DOCGEN_FAILED`/`STAGE_TIMEOUT` failures; the `supervisor` package gives embedding hosts the same runs asynchronously
  - **`make pack`** (scripts/pack.sh) — release artifacts: `perception-runtime-<ver>.tar.gz` (whitelist-packed runtime with prebuilt `dist/<platform>/` loader+graphmcp pairs and a docgen assets mirror) and statically linked `scv-<ver>-<os>-<arch>` engine binaries, their `--version` stamped from this changelog at build time
  - **perceive.py additions** — `--version` handshake (`scv_version`/`contract`, compared by major), tier-start log lines the engine maps to live stage events, the prebuilt-binary freshness gate, and the O_EXCL build lock around dist builds

## [v0.13.0] - 2026-11-01

### Changed
- **vectra upgraded v0.6.0 → v0.14.4** (both `perception/loader` and `perception/graphmcp`). Every API SCV uses kept its v0.6 signature (`New/AddNode/UpsertEdge/IndexProperty/Seal/SaveFile/LoadFile/Cycles/NodeByID/NodeByKey/EdgeCount/Stats/Cypher`, `Node`/`Edge`/`Cycle`), so the upgrade is source-invisible; snapshots written by the new version stamp store v8 and old (store v3) snapshots still load. SCV inherits vectra's v0.9–v0.11 performance arc (3.6x ingest at 1M scale, allocation-free query paths) for loader builds and graphmcp serving.

### Added
- **Full-text indexes on `name`/`path`** (vectra v0.12 FTS + v0.13.1 `CONTAINS` pushdown): the loader declares bigram full-text indexes over the two properties agents fuzzy-search most, so `WHERE n.name CONTAINS '...'` and `WHERE n.path CONTAINS '...'` narrow through the gram buckets instead of scanning every node. Semantics identical with or without the declaration; undeclared keys keep scanning. Covered by `TestSnapshotFullTextIndexes` (declaration survives the SaveFile→LoadFile roundtrip; CONTAINS answers unchanged).
- **`impact` tool in `scv-graph-mcp`** (vectra v0.7 `Reachable`): transitive blast-radius analysis from one node — `direction=out` (default) answers "what does changing X affect", `direction=in` answers "what does X depend on", optionally filtered by edge labels (`INJECTS`, `CALLS`, ...). Start node excluded from the reported set; covered by `TestImpact` (ring + CALLS-tail fixture: direction, label isolation, limit/total accounting, unknown node/repo errors).
- `scv-graph-mcp`'s `cypher` tool description now documents the wider clause set (`WITH`, `UNWIND`, `OPTIONAL MATCH` — vectra v0.13) and the full-text `CONTAINS` behavior.

### Evaluation
- Regression green on vectra v0.14.4: loader Go tests · graphmcp Go tests · analyzer pytest **193** · perception integration suite **70** · fixture check **OK** (9 repos incl. the Spring Boot fatal/tolerated cycle expectations).

## [v0.12.0] - 2026-10-20

### Added
- **Perception v3 — six-language structure layer** — deep structural analysis now runs on **Java, Python, JavaScript, TypeScript, Go, and Rust** (previously Java-only; every non-Java repository skipped the tier with no structure graph). One structure graph per repository; nodes carry `lang`
  - Five new tree-sitter extractors (`structure/python_extractor.py`, `structure/jsts_extractor.py` — JS + TS in one module, `structure/go_extractor.py`, `structure/rust_extractor.py`, plus `structure/langs.py` as the canonical language table) on a graphify-aligned two-pass CALLS design: per-file name tables (pass 1), cross-file symbol binding (pass 2), per-language builtin blocklists, and the v2 discipline throughout — unresolved endpoints are dropped and counted, never guessed, never dangled
  - **New `IMPORTS` edge** (File→File, uniform across all six languages): external imports emit no edge and no count; in-repo imports whose symbol fails to bind (Go identifier-use miss, Rust unknown `use` target, Python unknown from-import, JS re-export beyond one hop) emit no edge and count into `unresolved_refs`
  - **Go `IMPLEMENTS` by syntactic method-set matching** (the one relation graphify does not extract at all): a type covers every interface method (incl. methods promoted through struct embedding) with matching signature → edge; `IMPLEMENTS` edges now carry `kind: declared|method-set` (all languages) and Go method-set edges add `receiver: value|pointer` (only `*T` satisfies when pointer-receiver methods are needed); generic type-set constraints (`A | B`, `~T`) are REFERENCES, never IMPLEMENTS; satisfaction made unverifiable by an embedded external type is counted in `meta.structure.go_unverifiable_satisfaction`, never guessed
  - `meta.languages` (sorted set of languages actually emitted, replaces the static `["java"]`) and `meta.structure.by_lang` per-language counts `{lang: {files, types, methods, call_edges}}`, plus `import_edges` — top-level counters stay aggregate sums (backward compatible); Java Type/Method nodes gain the `lang` property and Java single-type imports now produce IMPORTS edges (additive output-schema changes; java fixture counts change only by `import_edges`)
  - **Config migration**: new key `structure_languages` — default ALL six languages enabled; an existing `~/.scv/config.json` without the key keeps full behavior (all languages on, no action needed); unknown values warn into `perception.log` and are ignored; an empty list turns the structure tier off entirely; the tier now runs when ANY enabled language has ≥ 1 source file, and `not-framework` occurs only when no enabled language is present; `structure_extensions` (Spring Boot) stays orthogonal and java-only
  - Fixtures: `python-complex` and `golang-complex` flip from skip-path assertions to positive ground truths (golang asserts the full method-set IMPLEMENTS multiset incl. one pointer-receiver case, one embedding-promotion case, and one honest-miss external-embed case with its frozen `go_unverifiable_satisfaction` count); new `ts-complex` (TS + JS: interfaces, implements, this-calls, imports, re-export chain), `rust-complex` (nested mods, traits + impls, use-paths, dyn receiver), `mixed-polyglot` (java + python + ts in one graph), and `ruby-plain` (deliberate skip case)

### Evaluation
- `make test` green in both extension modes: analyzer pytest **193** · perception suite **70** (zero skips) · loader and graphmcp Go tests · fixture check OK (`make test` and `make test EXTENSIONS=`)
- `golang-complex` analyzer run (`--languages go`): `meta.languages: ["go"]`, `by_lang.go = {files: 5, types: 10, methods: 24, call_edges: 15}`, `import_edges: 4`, `go_unverifiable_satisfaction: 1` — and the method-set IMPLEMENTS multiset matches the frozen ground truth (pointer-receiver `AuditLog`/`Memory`, value-receiver `ReadOnlyLog`, one honest miss)
- `MATCH (n {lang:'go'})`, `MATCH (f:File)-[:IMPORTS]->(g)`, and the Go IMPLEMENTS query (edge props `kind`/`receiver` visible via `RETURN e`) all answer from a v3 snapshot through the unchanged graphmcp

## [v0.11.1] - 2026-10-19

### Fixed
- **Perception no longer reuses a stale Go binary — phantom dependency cycles in the user report.** `run_loader` and `build_graphmcp` built their binaries only when the file was missing, so an installation that predated a loader change kept running the loader it first built. A 2026-10-13 loader predated the 2026-10-15 INJECTS cycle filter and graded every SCC as `tolerated`, including CALLS-only mutual recursion and single-node self loops — so an upgraded checkout silently disagreed with its own source. Both tiers now rebuild when any Go source or `go.mod` is newer than the binary.
- Cycle counts and cycle grades now reflect the current loader on every machine, not whatever version happened to be cached in `~/.scv/perception/dist/`.

### Added
- `SCV_PERCEPTION_CONFIG` — optional env var pointing `perceive.py` at an alternate config file. Unset, it reads `~/.scv/config.json` exactly as before. It exists so the fixture suite can exercise structure mode without rewriting the user's config.
- **Perception fixture harness** (`perception/fixture/`) — multi-language source trees that exercise `perceive.py` the way `scv run` Step 5.5 does, wired into `make test` as its last step:
  - `java-springboot-monolith` — Java 21 / Spring Boot 3: every injection style (constructor, field, setter, `@Bean` method), `@Qualifier` / `@Primary` / collection / `Optional` / `@Lazy` / `@Value` cases, conditional assembly, and two cycles graded on purpose — one fatal (constructor) and one tolerated (field)
  - `java-springboot-multimodule` — Gradle multi-module with the boot class in a submodule and injection crossing module boundaries
  - `java-plain-core` — plain Java 21 with no Spring, which is analysed only in structure mode
  - `python-complex`, `golang-complex` — assert the Java-only skip path stays clean (exit 0, `status: skipped`, no structure graph)
- `make test EXTENSIONS=` runs the same suite in structure-only mode. Bean-level assertions are skipped there because that mode produces no beans by design.

### Known limitations
- Wildcard (on-demand) imports hide a class's stereotype: a `@RestController` reached through `import org.springframework.web.bind.annotation.*;` is extracted into the structure layer but never becomes a bean. Real Spring codebases use this form often. Frozen by `StatusController` in the monolith fixture — the check asserts it is *not* a bean, so closing the gap requires inverting that assertion.

### Evaluation
- `make test` green: analyzer pytest 72 · perception suite 51 · loader and graphmcp Go tests · fixture check OK in both extension modes
- Monolith fixture: 19 beans / 23 INJECTS edges, fatal 1, tolerated 1 — matching the hand-built ground truth
- Multi-module fixture: 5 beans / 2 edges, both cross-module edges present

## [v0.11.0] - 2026-10-15

### Changed
- **Perception v2 engine — uv + Python + tree-sitter replaces the JVM default path** (design docs under `docs/superpowers/`, two-round subagent-audited spec + plan):
  - **No JDK required on the default path**: the analysis tier now runs `uv` + Python 3.11+; JDK/Gradle footnotes retired (uv-missing/analyzer-failed replace them)
  - **Language-agnostic structure layer**: File / Type / Method nodes with CONTAINS / CALLS / IMPLEMENTS / EXTENDS / REFERENCES edges, syntactic FQN resolution (package + imports + qualified forms), honest drop+count accounting for unresolvable endpoints
  - **Language extension points**: `structure_extensions: ["springboot"]` config (default on) gates the Bean/INJECTS layer; unknown extensions warn + are ignored; with no extension enabled the structure core runs standalone (marker-file Java detection, structure-mode summary line)
  - **Precision preserved**: the tree-sitter springboot extension reproduces the Spoon engine's outputs exactly on all 5 frozen fixtures (multiset ground truth; `make crosscheck` in `perception/` diffs both engines)
  - Loader now grades dependency cycles from INJECTS edges only (CALLS mutual recursion no longer surfaces in the user cycle summary); installer ships the analyzer (uv project + lock) instead of adapter sources
  - The Spoon adapter remains in-tree as a test-time cross-validation engine
- `structure_build_execution` config key removed (obsolete — the default path executes no build tools; migration note above); `structure_extensions` added

### Evaluation
- Analyzer pytest 72 · perception suite 51 (zero skips, real-chain integration + full query matrix) · loader/graphmcp Go tests · Spoon adapter 5/5 · crosscheck 5/5 · acceptance matrix 10/10 (incl. no-JDK full chain to the MCP hint)

## [v0.10.0] - 2026-10-14

### Added
- **Graph query access: repo + Cypher** — `scv-graph-mcp`, a multi-repo query server over every `~/.scv/analysis/*/structure.vg`: one MCP registration (`scv-graph`) serves ALL analyzed repositories with `repos` / `cypher(repo, query)` / `get_node(repo, key)` / `refresh` tools; agents query by repo name plus a Cypher-subset pattern language and get full node info (stereotype, beanName, type, source, conditions)
  - Built automatically by the perception Go tier; the completion-report hint prefers the multi-repo registration, falling back to per-snapshot `vectra-mcp` (`scv-structure`)
  - perception/README documents the query surface with examples (stereotype census, dependency pairs, `*1..2` transitive impact)
- **Vectra v0.6.0 upgrade** — cycle grading now reads `Cycle.Edges` directly (intra-cycle edges with props); v3 snapshots persist property-index declarations, so stereotype-anchored queries work from snapshots (previously `lookup_property` was unavailable in `-snapshot` mode)

### Changed
- `install.sh` perception whitelist ships the `graphmcp/` module

### Test matrix — Spring Boot 2 + 3, full-chain query assertions
- Three new fixtures with hand-computed ground truth:
  - `boot2-legacy` (Boot 2.7): javax lifecycle, field injection, `@Autowired` multi-ctor selection, abstract-base inherited injection, competing `@Profile` beans, `@Value`-mixed ctor — 15 beans / 10 edges / 4 ambiguous
  - `boot3-modern` (Boot 3.5, Java 21): sealed interface + record beans, record constructor binding of a record `@ConfigurationProperties`, `@Primary` collapse, jakarta lifecycle, switch expressions — 12 beans / 6 edges / 0 ambiguous
  - `boot2-multi` (Boot 2.7, 3 modules): boot entry point in the web submodule, cross-module DI — 6 beans / 4 edges
- `PerceptionRegressionTest` grows to 5 fixture cases (gradle-lombok-sample, torture-app, boot2-legacy, boot3-modern, boot2-multi)
- `test_perceive_query_matrix`: per fixture the FULL chain (perceive → structure.vg → scv-graph-mcp) is asserted — per-stereotype Cypher census against ground truth, cross-module dependency pairs, ambiguity counts; one server instance serves all five repos
- `graphmcp`: cross-repo isolation test (no node leakage between repositories)

## [v0.9.0] - 2026-10-14

### Added
- **Code Perception capability (`perception/`)** — `/scv run` now auto-detects supported frameworks and runs deep structural analysis; users never see the implementation language
  - **Spring Boot adapter** (`perception/adapters/springboot/`): Spoon-based static extractor mapping components (services, controllers, repositories, configuration beans) and their dependency edges — multi-module Gradle & Maven, Lombok `@RequiredArgsConstructor`, constructor/field/setter/`@Bean`-method injection, `@Qualifier`/`@Primary`/by-name disambiguation, `List`/`Optional` unwrapping, inherited `@Autowired` fields, conditional-assembly annotations recorded as metadata; validated 100% against hand-computed ground truth on spring-petclinic and two bundled fixtures (12/8 and 30/24 bean/edge baselines asserted by `gradle test`)
  - **Tiered runtimes with graceful degradation** (`perceive.py`): structure.json (JDK 17+) → structure.vg query file (Go 1.27+) → `scv-structure` MCP registration hint (vectra-mcp); every missing tier degrades to a single attributable footnote, never fails the run; `@ConditionalOn*`/`@Profile` truth values are flagged, not guessed
  - **Security policy**: remote-cloned repositories are analyzed in a no-build degraded mode (`structure_build_execution: local-only` default) — build tools never execute inside untrusted repos
  - **Circular-dependency grading**: constructor cycles reported as startup-fatal, field/setter cycles as tolerated (container-tolerated)
  - **SCV touchpoints (bilingual)**: `run.md` Step 5.5, ARCHITECTURE template "Component Dependencies" section rendered strictly from structure.json, `structure_analysis_enabled` / `structure_build_execution` config keys, install.sh whitelist copy
- **Subagent evaluation (`eval/ --target agent`)** — smelt agent-mode evaluation for `project-analyzer` (both languages): 4+4 behavior cases (four-doc workflow discipline, structure-data rendering, deep-analysis mode gating), mini-orders Spring Boot fixture with an embedded constructor cycle, sandboxed tool set, `WriteContains` content assertions
- **Design docs** — audited spec + implementation plan under `docs/superpowers/` (two-round subagent audit; five blockers fixed pre-implementation)

### Changed
- **`project-analyzer` subagent (en + zh-cn)** — evaluation-driven improvements:
  - frontmatter `name` field added; non-existent `LSP` tool removed from the allowlist
  - new **Boundaries** section: deliverables-only, read-only analysis, no shell when deep analysis is off (hard rule at the execution step), hand-back conditions, fail-loudly rule
  - Structure Data rendering instruction and checklist items added; Chinese output must use 「启动级」/「容忍级」 cycle-grading wording
  - "Bean injection" → "dependency injection" (vocabulary rules); Phase 2.5 examples compressed, duplicated guidance consolidated

### Evaluation results (smelt, n=1 per case)
- project-analyzer en: overall **77.1 (C) → 95.1 (A)**; behavior 75.0 → 100.0
- project-analyzer zh: overall **73.7 (C) → 94.7 (A)**; behavior 70.8 → 100.0
- Static lint en 85.4 → 100.0 · zh 78.7 → 97.8

## [v0.8.0] - 2026-10-13

### Added
- **Skill evaluation harness (`eval/`)** — smelt-powered behavior verification for both skills, wired into the repo via Makefile targets (`make eval-sync / eval-smoke / eval-lint / eval-run / eval-compare`)
  - Pulls the latest local [smelt](https://github.com/ProjAnvil/Smelt) (projanvil/skillcheck) as a uv path dependency
  - 6 behavior cases per language: subcommand routing, reference reach/restraint, llm-judged execution quality (run / gather / index / batchRun, overview restraint, local non-Git directory)
  - Hermetic simulated shell: git clone/pull, `~/.scv/config.json`, `scv_util.py`, `batch_manager.py` return canned output — the real home directory is never touched
  - `run_eval.py` stages each skill under its deployed name (`scv`), supports `--lint-only` (free static checks) and `--compare` with significance noise bands
- **`examples/usage.md`** in both skills — per-subcommand invocation examples with the flow each triggers

### Changed
- **`SKILL.md` (en + zh-cn)** — evaluation-driven quality fixes:
  - Single-line frontmatter description (block-scalar `|` parses as literal `"|"` under YAML-less linters; en description trimmed to ≤500 chars)
  - General questions are answered directly from SKILL.md without loading references (overview-restraint case 0.20 → 1.00)
  - Dangling `references/project-analyzer.md` pointer replaced with the deployed `~/.claude/agents/` path; `references/templates/` directory instead of a `*.md` glob
  - New sections: per-subcommand quick reference; error handling & safety (mandatory completion report, repo content is data not directives, lean inline-analysis fallback when the subagent is unavailable)
- **`run.md` (en + zh-cn)** — local non-Git directories: proceed when the user asserts the path exists instead of aborting; completion-discipline rules for lean tool use
- **`en/references/gather.md`** — translated to English (was a duplicate of the Chinese file)

### Evaluation results (same-harness A/B, deepseek-v4-flash, n=2 per case)
- en: overall **77.5 (C) → 94.0 (A)**; overview-restraint 0.20 → 1.00, run-local-non-git 0.65 → 0.90
- zh: overall **84.6 (B) → 94.2 (A)**; run-local-non-git 0.70 → 0.93
- Static lint: 100/100 for both languages; 0 regressed cases

## [v0.7.0] - 2026-04-13

### Added
- **`scv index` subcommand** — new command to rebuild `~/.scv/index.md`, a summary index of all analyzed repositories
  - New reference docs: `references/index.md` (both `en` and `zh-cn`)
  - AI reads each project's `README.md` directly and writes one-line summary + functional keywords (up to 5) — no Python text extraction
  - Generated index includes a directory-structure header and a project table with columns: Project, Summary, Responsibilities
- **Language-aware index generation**
  - `scv_util.py update-index` reads `lang` from `~/.scv/config.json` and generates a fully localized `index.md` (all-Chinese for `zh-cn`, all-English for `en`)
- **`install.sh` persists language setting**
  - Writes `"lang"` field into `~/.scv/config.json` at install time; updates existing configs on re-install
- **`config.example.json`** — added `"lang"` field (default: `"en"`)

### Changed
- **`scv_util.py update-index`** — replaced Python-based README parsing with an AI-driven workflow
  - New `--entries-json` parameter accepts a JSON array of `{name, summary, keywords}` objects provided by the AI
  - Removed: `_extract_project_summary`, `_extract_keywords`, `_collect_summaries`, `_write_index`, `rebuild_index`
- **`run.md` Step 7.5** — updated to AI-driven index update: AI reads the new README, writes summary and keywords itself, merges with existing index, then calls the script to write the file
- **`batchRun.md` Step 6.5** — updated to delegate to `references/index.md` workflow instead of calling the script directly
- **`SKILL.md`** (both `en` and `zh-cn`) — added `index` subcommand to description, command list, and routing table

## [v0.6.1] - 2026-03-27

### Added
- **Multi-language installer support**
  - `install.sh` now accepts `--lang` parameter (`en` or `zh-cn`)
  - Default language is English (`en`)
  - Usage: `./install.sh --lang=zh-cn` or `./install.sh --lang zh-cn`

- **New config options in config.example.json**
  - `batch_size`: Control parallel analysis batch size (default: 5)
  - `deep_analysis_enabled`: Toggle deep analysis mode (default: false)

## [v0.6.0] - 2026-03-25

### Added
- **Deep Analysis with codebones Integration**
  - New progressive deep dive strategy: skeleton overview → targeted `codebones get` for full implementations
  - `codebones get <symbol>` - Fetch complete source code of specific classes/methods on-demand
  - `codebones search <query>` - Search symbols and trace dependencies across the codebase
  - `codebones outline <path>` - Get file/directory structure without reading full content
  - 85% token reduction compared to reading all files, while still getting full implementation details

- **Enhanced project-analyzer Agent**
  - Added `Bash` tool to execute codebones CLI commands during deep analysis
  - New Phase 2.5 deep analysis workflow with on-demand code fetching
  - Framework-specific extraction patterns (Java/Spring, Python/FastAPI, Go, Node.js/NestJS)
  - Enhanced output sections: Service dependencies, API method chains, business rules from actual code

### Changed
- **Deep Analysis Workflow Refactored**
  - Previously: Only generated skeleton file (85% token savings) but stopped there
  - Now: Skeleton overview → identify key symbols → `codebones get` for actual implementations
  - Deep analysis is now truly "deep" - fetches complete implementations when needed

### Dependencies
- **codebones** (optional): Required for deep analysis mode
  - Install: `pip install codebones` or `cargo install codebones`
  - GitHub: [https://github.com/creynir/codebones](https://github.com/creynir/codebones)

## [v0.5.0] - 2026-03-17

### Added
- **Incremental analysis (skip unchanged repos)**
  - `batchRun` and `run` now detect the HEAD commit of each repository before analysis
  - Repos whose HEAD commit hasn't changed since the last analysis are skipped automatically
  - Per-repo `.scv_metadata.json` stores the last-analyzed commit hash and timestamp
  - `batchRun` plan step marks unchanged repos as `skipped`, `complete` step writes metadata on success
  - `run.md` updated with commit detection (Step 4), metadata writing (Step 6), and updated step numbering

- **`scv_util.py` — new CLI utility script**
  - Provides three CLI commands: `get-commit-info`, `check-skip`, `write-metadata`
  - `check-skip` exits with code `2` when a repo can be skipped (no changes since last run)
  - `write-metadata` writes `.scv_metadata.json` to the analysis output directory
  - Also importable as a Python module (used by `batch_manager.py`)

- **`git_op.py` enhancements**
  - Added `get_head_commit(repo_path)` to retrieve the current HEAD commit hash
  - Added `get_commit_info(repo_path)` to return commit hash + author + message as a dict

### Changed
- **`batch_manager.py` refactored**
  - `plan()` now marks repos with unchanged commits as `skipped` before dispatching subagents
  - `complete()` writes `.scv_metadata.json` via `scv_util` after successful analysis
  - Imports migrated from removed `metadata.py` to `scv_util.py`

- **`project-analyzer` agent updated (en + zh-cn)**
  - Added `Current Commit` as an input parameter passed by the orchestrator
  - Clarified that the agent displays the commit in its output but does not write metadata itself

- **`batchRun.md` updated (en + zh-cn)**
  - Plan output example now includes `skipped_repos` and per-repo `skipped` flag
  - Step 4 documents the skip logic and exit-code handling
  - Step 5 summary includes skipped repo count

### Removed
- **`metadata.py`** — logic fully consolidated into `scv_util.py`

## [v0.4.1] - 2026-03-09

### Fixed
- **batchRun concurrency control**
  - Added explicit batch processing pseudocode with `TaskOutput(block=true)` to enforce waiting
  - Added strict execution requirements to prevent forking more than 5 subagents per turn
  - Added warning about why concurrency must be limited (resource consumption, API rate limiting)
  - Updated both English and Chinese versions of `batchRun.md`

## [v0.4.0] - 2026-03-13

### Changed
- **Migrated from Commands to Skill architecture**
  - Converted `scv.run`, `scv.batchRun`, `scv.gather` commands into a unified `scv` skill
  - New subcommand syntax: `/scv run`, `/scv batchRun`, `/scv gather`
  - Updated `install.sh` to install skill instead of commands
  - Old commands are automatically removed during installation

- **Language-specific skill structure**
  - Separated English and Chinese skills into `skills/en/` and `skills/zh-cn/`
  - Each language skill is self-contained with its own templates
  - Install script copies selected language skill as `~/.claude/skills/scv`
  - Removed `prompts/` and `commands/` directories (now integrated into skills)

- **Unified analysis engine with project-analyzer subagent**
  - Both `run` and `batchRun` now use the same `project-analyzer` subagent
  - Consistent analysis quality across single and batch operations
  - Context isolation for all repository analyses

### Added
- **New agent definition with bilingual support: `agents/{en,zh-cn}/project-analyzer.md`**
  - Specialized subagent with optimized tool set (Read, Write, Glob, Grep, LSP)
  - Single-purpose deep code analysis agent
  - Generates 4 standardized documents (README, SUMMARY, ARCHITECTURE, FILE_INDEX)
  - Language-specific agent installed based on `--lang` parameter

- **Subagent-based parallel execution for batchRun**
  - Each repository analysis runs in an independent subagent
  - Maximum 5 concurrent subagents with batched processing
  - TodoWrite-based task tracking for progress visibility
  - True parallel processing with isolated contexts
  - Prevents context bloat when analyzing multiple repositories

### Architecture
- **Unified flow:**
  ```
  /scv run <path>     → Agent(project-analyzer) → 4 docs
  /scv batchRun       → Agent(project-analyzer) × N (max 5 parallel) → 4 docs × N
  ```

- **Directory structure:**
  ```
  SCV/
  ├── agents/
  │   ├── en/
  │   │   └── project-analyzer.md    # English agent definition
  │   └── zh-cn/
  │       └── project-analyzer.md    # Chinese agent definition
  ├── skills/
  │   ├── en/                        # English skill
  │   │   ├── SKILL.md
  │   │   └── references/
  │   │       ├── run.md             # Uses project-analyzer subagent
  │   │       ├── batchRun.md        # Uses project-analyzer subagent (max 5 parallel)
  │   │       ├── gather.md
  │   │       └── templates/
  │   └── zh-cn/                     # Chinese skill (same structure)
  └── install.sh                     # Installs agent + skill based on --lang
  ```

## [v0.3.0] - 2026-03-06

### Added
- **Project Analyzer Enhancements**
  - Added "Recommended Tools" section with guidance on using Glob, Grep, Read, and LSP
  - Added "Template Syntax Reference" table explaining placeholder, loop, and conditional syntax
  - Added "Edge Cases Handling" section covering 7 common scenarios
  - Added "Output Checklist" for quality verification before completion
  - Added token optimization tips for large projects

### Changed
- **Project Analyzer Improvements**
  - Enhanced "Execution Instructions" with concrete 3-step workflow
  - Moved output language setting to the beginning of the document
  - Expanded "Analysis Principles" with more actionable guidance
  - Improved overall structure and clarity for both English and Chinese versions

### Fixed
- **Installation Script**
  - Fixed `install.sh` to only remove `scv.*` commands instead of entire `~/.claude/commands` directory
  - Prevents accidental deletion of other user-installed Claude commands

## [0.2.0] - 2026-01-30

### Changed
- Restructured prompts directory with multi-language support (en, zh-cn)

## [v0.1.0] - 2025-01-28

### Added
- Initial project release with MIT license
- SCV (Source Code Viewer) core functionality
- Project analyzer prompts and templates
- Skills: `scv.run`, `scv.batchRun`, `scv.gather`

[Unreleased]: https://github.com/ProjAnvil/SCV/compare/v0.15.3...HEAD
[v0.15.3]: https://github.com/ProjAnvil/SCV/compare/v0.15.2...v0.15.3
[v0.15.2]: https://github.com/ProjAnvil/SCV/compare/v0.15.1...v0.15.2
[v0.15.1]: https://github.com/ProjAnvil/SCV/compare/v0.15.0...v0.15.1
[v0.15.0]: https://github.com/ProjAnvil/SCV/compare/v0.14.4...v0.15.0
[v0.6.0]: https://github.com/projanvil/SCV/compare/v0.5.0...v0.6.0
[v0.5.0]: https://github.com/projanvil/SCV/compare/v0.4.1...v0.5.0
[v0.4.1]: https://github.com/projanvil/SCV/compare/v0.4.0...v0.4.1
[v0.4.0]: https://github.com/projanvil/SCV/compare/v0.3.0...v0.4.0
[v0.3.0]: https://github.com/projanvil/SCV/compare/0.2.0...v0.3.0
[0.2.0]: https://github.com/projanvil/SCV/compare/v0.1.0...0.2.0
[v0.1.0]: https://github.com/projanvil/SCV/releases/tag/v0.1.0
