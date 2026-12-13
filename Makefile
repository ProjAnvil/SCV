# SCV eval — smelt-powered skill evaluation. Details: eval/README.md
#
#   make eval-sync && make eval-smoke     # setup + credential check
#   make eval-run                         # full evaluation (behavior + writing + lint + challenge)
#   make eval-lint                        # static lint only — free, no LLM calls
#   make eval-compare                     # diff two saved runs (see COMPARE_LANG/OLD_TAG/TAG)

EVAL_DIR      := eval
TAG           ?= optimized
TIMES         ?= 2
LANGS         ?= all
COMPARE_LANG  ?= en
OLD_TAG       ?= baseline

.PHONY: eval-sync eval-smoke eval-lint eval-run eval-compare eval-clean eval-readvg

eval-sync: ## install eval deps (smelt via path from ../Smelt)
	cd $(EVAL_DIR) && uv sync

eval-readvg: ## bilingual Smelt routing check with local Ollama and a real Vectra snapshot
	cd $(EVAL_DIR) && uv run --no-sync python verify_readvg.py

eval-smoke: ## one cheap LLM call to verify eval/.env credentials
	cd $(EVAL_DIR) && uv run python smoke_env.py

eval-lint: ## static lint of both skills (staged as the deployed 'scv' dir)
	cd $(EVAL_DIR) && uv run python run_eval.py --lint-only --tag $(TAG)-lint

eval-run: ## full evaluation; TAG names the reports (reports/<lang>-<TAG>.{md,json})
	cd $(EVAL_DIR) && uv run python run_eval.py --lang $(LANGS) --times $(TIMES) --tag $(TAG)

eval-compare: ## per-case diff with significance bands: $(COMPARE_LANG)-$(OLD_TAG).json vs $(COMPARE_LANG)-$(TAG).json
	cd $(EVAL_DIR) && uv run python run_eval.py --compare reports/$(COMPARE_LANG)-$(OLD_TAG).json reports/$(COMPARE_LANG)-$(TAG).json

eval-clean: ## remove generated reports
	rm -rf $(EVAL_DIR)/reports/*

# Core (single Go module) — the scv binary is the only shipped Go artifact.

.PHONY: build test test-integration race cover pack smoke

build: ## compile all packages and the scv binary
	go build ./...

test: ## unit tests + coverage gate (>=80% on the core pipeline packages)
	go test ./... -race -coverprofile=cover.out && go tool cover -func=cover.out | awk '$$3+0 < 80 && $$1 ~ /internal\/core\/(config|docgen|env|job|query|repo|run)\// {print; f=1} END {exit f}'

race: ## all tests with the race detector
	go test -race ./...

test-integration: ## integration tests (build tag `integration`; see tests/README.md)
	go test -tags=integration ./tests/ -v -timeout 20m

cover: ## write cover.out plus an HTML report
	go test ./... -race -coverprofile=cover.out
	go tool cover -html=cover.out -o cover.html

pack: build ## build release artifacts: runtime tarball + scv binaries (scripts/pack.sh)
	bash scripts/pack.sh

smoke: ## hermetic smoke test driven by .env (scripts/smoke.sh)
	bash scripts/smoke.sh
