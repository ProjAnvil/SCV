#!/usr/bin/env bash
# Smoke test: load .env, point SCV_HOME at a temp home, run scv against a
# tiny Go project in /tmp, and check the NDJSON event stream.
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
env_file="${SCV_ENV_FILE:-$root/.env}"
if [[ ! -f "$env_file" ]]; then
  echo "smoke: missing $env_file (copy .env.template to .env and fill in)" >&2
  exit 1
fi

work="$(mktemp -d /tmp/scv-smoke.XXXXXX)"
trap 'rm -rf "$work"' EXIT
mkdir -p "$work/home" "$work/repo"
cat > "$work/repo/go.mod" <<'EOF'
module example.com/smoke

go 1.21
EOF
cat > "$work/repo/main.go" <<'EOF'
package main

func main() {}
EOF

echo "smoke: building scv"
(cd "$root" && go build -o "$work/scv" ./cmd/scv)

# The shell's SCV_HOME wins: loadDotEnv never overrides existing variables.
export SCV_HOME="$work/home"
scv=("$work/scv" --env-file "$env_file")

echo "smoke: model show"
"${scv[@]}" model show --quiet

echo "smoke: scv run"
out="$work/events.ndjson"
"${scv[@]}" run "$work/repo" --project smoke --quiet > "$out" || true
python3 - "$out" <<'PY'
import json, sys
lines = [l for l in open(sys.argv[1]) if l.strip()]
events = [json.loads(l) for l in lines]
if not events:
    raise SystemExit("smoke: no events emitted")
if not any(e.get("type") == "job_result" for e in events):
    raise SystemExit("smoke: missing job_result event")
print("smoke: %d events, job_result present" % len(events))
PY

echo "smoke: OK (home $work/home)"
