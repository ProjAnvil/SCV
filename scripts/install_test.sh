#!/usr/bin/env bash
# Exercise packaging and both install modes without Go, Python or network access.
set -euo pipefail
cd "$(dirname "$0")"
fixture="$PWD/.install-test-$$-$RANDOM"
mkdir -m 700 "$fixture"
trap 'rm -rf "$fixture"' EXIT
mkdir -p "$fixture"/{scripts,tools,perception/{loader,graphmcp,native}}
cp pack.sh install.sh "$fixture/scripts/"
cd "$fixture"
echo '## [v1.2.3]' > CHANGELOG.md
for lang in en zh-cn; do
  mkdir -p "agents/$lang" "skills/$lang/references/templates"
  echo "$lang" > "agents/$lang/project-analyzer.md"
  echo "$lang" > "skills/$lang/references/templates/SUMMARY.template.md"
done
export PATH="$PWD/tools:$PATH" SCV_HOME="$PWD/home with spaces"
unset SCV_PACK_PLATFORMS
export SCV_PACK_OUT="$PWD/release"
cat > tools/go <<'EOF'
#!/usr/bin/env bash
set -eu
[[ $1 == build && $CGO_ENABLED == 0 ]]
shift
tags=lite
while [[ $# -gt 1 ]]; do
  case $1 in
    -C) cd "$2" ;;
    -tags) tags=$2 ;;
    -ldflags) [[ $2 == '-X main.engineVersion=v1.2.3' ]] ;;
    -o) output=$2 ;;
    *) exit 1 ;;
  esac
  shift 2
done
echo "$GOOS-$GOARCH ${PWD##*/} $1 $tags" > "$output"
chmod +x "$output"
EOF
cat > tools/curl <<'EOF'
#!/usr/bin/env bash
set -eu
echo "$*" >> "$SCV_PACK_OUT/requests"
[[ $1 == -fsSL && $2 == -o && $4 == https://github.com/ProjAnvil/SCV/releases/download/v1.2.3/* ]]
cp "$SCV_PACK_OUT/${4##*/}" "$3"
EOF
chmod +x tools/*
bash scripts/pack.sh --offline-only
for platform in linux-amd64 linux-arm64 darwin-amd64 darwin-arm64; do
  for variant in lite full; do
    file="$SCV_PACK_OUT/scv-v1.2.3-$platform-offline-$variant.tar.gz"
    [[ -s $file.sha256 ]]
    [[ $(tar -xOzf "$file" perception/dist/scv-perception) == "$platform native . $variant" ]]
  done
done
case $(uname -m) in x86_64) arch=amd64 ;; *) arch=arm64 ;; esac
host="$(uname -s | tr '[:upper:]' '[:lower:]')-$arch"
archive="$SCV_PACK_OUT/scv-v1.2.3-$host-offline-lite.tar.gz"
installer="$SCV_PACK_OUT/install.sh"
bash "$installer" --offline "$archive"
[[ ! -e $SCV_PACK_OUT/requests ]]
[[ -x $SCV_HOME/bin/scv && -x $SCV_HOME/perception/dist/scv-perception ]]
grep -q "^$host .* ./cmd/scv lite$" "$SCV_HOME/bin/scv"
grep -qx "$host loader . lite" "$SCV_HOME/perception/dist/loader/perception-loader"
grep -qx "$host graphmcp . lite" "$SCV_HOME/perception/dist/graphmcp/scv-graph-mcp"
grep -qx zh-cn "$SCV_HOME/perception/docgen/zh-cn/SUMMARY.template.md"
touch "$SCV_HOME/config"
bash "$installer" --online v1.2.3 full
[[ -f $SCV_HOME/config && $(wc -l < "$SCV_PACK_OUT/requests") -eq 2 ]]
native="$SCV_HOME/perception/dist/scv-perception"
grep -qx "$host native . full" "$native"

reject() {
  if bash "$installer" --offline "$archive" 2>error; then
    echo 'Unexpected success' >&2
    exit 1
  fi
  grep -q "$1" error || { cat error >&2; exit 1; }
  grep -qx "$host native . full" "$native"
}
mv "$SCV_HOME/perception/docgen" assets
ln -s "$PWD/assets" "$SCV_HOME/perception/docgen"
reject 'invalid directory'
unlink "$SCV_HOME/perception/docgen"
mv assets "$SCV_HOME/perception/docgen"
cp "$archive.sha256" original
echo 'invalid' > "$archive.sha256"
reject 'SHA256 mismatch'
mv original "$archive.sha256"
echo 'tampered' >> "$archive"
reject 'SHA256 mismatch'
mkdir payload
tar -xzf "${archive%-lite.tar.gz}-full.tar.gz" -C payload
ln -s "$PWD" payload/perception/docgen/en/bad.template.md
tar -czf "$archive" -C payload perception/docgen/en/bad.template.md
(cd "$SCV_PACK_OUT" && shasum -a 256 "${archive##*/}") > "$archive.sha256"
reject 'unexpected archive entry type'

mkdir -p perception/{analyzer,adapters/example}
touch perception/perceive.py perception/adapters/example/MANIFEST.json
SCV_PACK_PLATFORMS="$host" bash scripts/pack.sh
[[ -x $SCV_PACK_OUT/scv-v1.2.3-$host && -s perception/docgen/en/SUMMARY.template.md ]]
tar -tzf "$SCV_PACK_OUT/perception-runtime-v1.2.3.tar.gz" > legacy
grep -qx "dist/$host/loader/perception-loader" legacy
grep -qx 'perceive.py' legacy
echo 'PASS: offline packaging and installation'
