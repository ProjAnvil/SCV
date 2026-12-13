#!/usr/bin/env bash
# Build the SCV release artifacts (spec section 11, Task 11):
#
#   1. perception-runtime-<ver>.tar.gz — the perception runtime, packed
#      from an EXPLICIT whitelist (exclusion by construction: nothing is
#      copied that is not on this list):
#        perceive.py
#        analyzer/            sources + uv.lock, without .venv/__pycache__
#        loader/              Go sources (own go.mod)
#        graphmcp/            Go sources (own go.mod)
#        adapters/*/MANIFEST.json   manifests only, no adapter sources
#        docgen/{en,zh-cn}/   mirror of agents/<lang>/project-analyzer.md
#                             + skills/<lang>/references/templates/*.template.md
#        dist/<platform>/     prebuilt loader + graphmcp pairs,
#                             CGO_ENABLED=0, linux/darwin x amd64/arm64
#   2. scv-<ver>-<os>-<arch> — the engine binary, same platforms,
#      statically linked (vectra is pure Go, so CGO_ENABLED=0 suffices).
#   3. scv-<ver>-<os>-<arch>-offline-{lite,full}.tar.gz, SHA256 sidecars
#      and install.sh. Pass --offline-only to skip the legacy runtime,
#      standalone binaries and in-checkout mirror.
#
# <ver> is the first "## [vX.Y.Z]" heading in CHANGELOG.md (the head
# section is [Unreleased] and is skipped).
#
# docgen mirror disposition: the mirror is GENERATED AT PACK TIME ONLY,
# both into the tarball and in-checkout at perception/docgen/ so a dev
# checkout satisfies docgen asset resolution (spec section 8) without
# unpacking a tarball. perception/docgen/ is never committed — it is
# listed in .gitignore.
#
# Knobs (environment):
#   SCV_PACK_PLATFORMS  space-separated platform ids to build
#                       (default: "linux-amd64 linux-arm64 darwin-amd64
#                       darwin-arm64"; the smoke test in pack_test.sh
#                       overrides this with just the current platform).
#   SCV_PACK_OUT        artifact directory (default: dist-release/,
#                       gitignored).
set -euo pipefail

repo_root=$(cd "$(dirname "$0")/.." && pwd)
cd "$repo_root"

offline_only=false
case "$*" in
  --offline-only) offline_only=true ;;
  "") ;;
  *) echo 'usage: bash scripts/pack.sh [--offline-only]' >&2; exit 2 ;;
esac

platforms=${SCV_PACK_PLATFORMS:-"linux-amd64 linux-arm64 darwin-amd64 darwin-arm64"}
outdir=${SCV_PACK_OUT:-dist-release}

# Version: first released "## [vX.Y.Z]" heading, skipping [Unreleased].
ver=$(sed -n 's/^## \[\(v[0-9]*\.[0-9]*\.[0-9]*\)\].*/\1/p' CHANGELOG.md | head -1)
if [ -z "$ver" ]; then
  echo "pack.sh: no '## [vX.Y.Z]' heading found in CHANGELOG.md" >&2
  exit 1
fi

mkdir -p "$outdir"
outdir_abs=$(cd "$outdir" && pwd)
stage="$outdir_abs/.pack-$$-$RANDOM"
mkdir -m 700 "$stage"
trap 'rm -rf "$stage"' EXIT
export COPYFILE_DISABLE=1

# mirror_docgen writes the docgen assets mirror into <dest>/<lang>/:
# project-analyzer.md from agents/, the *.template.md prompts flattened
# from skills/<lang>/references/templates/ — the packed layout
# internal/core/docgen resolves.
mirror_docgen() {
  local dest=$1 lang
  for lang in en zh-cn; do
    rm -rf "$dest/$lang"
    mkdir -p "$dest/$lang"
    cp "agents/$lang/project-analyzer.md" "$dest/$lang/project-analyzer.md"
    cp skills/"$lang"/references/templates/*.template.md "$dest/$lang/"
  done
}

echo "pack: version $ver, platforms: $platforms"

mirror_docgen "$stage/docgen"
cp scripts/install.sh "$outdir_abs/install.sh"

bundle="$stage/bundle"
mkdir -p "$bundle/bin" "$bundle/perception/dist"
cp -R "$stage/docgen" "$bundle/perception/"
pack_offline() {
  local archive="scv-$ver-$platform-offline-$1.tar.gz"
  shift
  (
    cd perception/native
    CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" \
      go build "$@" -o "$bundle/perception/dist/scv-perception" .
  )
  (
    cd "$bundle"
    tar -czf "$stage/$archive" bin/scv perception/dist/scv-perception \
      perception/dist/loader/perception-loader perception/dist/graphmcp/scv-graph-mcp \
      perception/docgen/{en,zh-cn}/{project-analyzer.md,*.template.md}
    cd "$stage"
    if command -v sha256sum >/dev/null; then
      sha256sum "$archive" > "$archive.sha256"
    else
      shasum -a 256 "$archive" > "$archive.sha256"
    fi
    mv "$archive" "$archive.sha256" "$outdir_abs/"
  )
}

# Prebuilt loader/graphmcp pairs and the engine binaries, one per
# platform. -o paths are absolute so `go build -C` directory changes
# cannot reinterpret them.
for platform in $platforms; do
  case "$platform" in
    linux-amd64|linux-arm64|darwin-amd64|darwin-arm64) ;;
    *) echo "Unsupported platform: $platform" >&2; exit 1 ;;
  esac
  os=${platform%-*}
  arch=${platform#*-}
  pair="$stage/dist/$platform"
  mkdir -p "$pair/loader" "$pair/graphmcp"
  echo "pack: building dist/$platform pair"
  CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" \
    go build -C perception/loader -o "$pair/loader/perception-loader" .
  CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" \
    go build -C perception/graphmcp -o "$pair/graphmcp/scv-graph-mcp" .
  echo "pack: building scv-$ver-$os-$arch"
  # -X stamps the CHANGELOG-derived version over main.engineVersion's
  # "dev" fallback, so `scv --version` on a shipped binary reports the
  # same version its artifact name carries.
  CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" \
    go build -ldflags "-X main.engineVersion=$ver" \
    -o "$bundle/bin/scv" ./cmd/scv
  if ! $offline_only; then cp "$bundle/bin/scv" "$outdir_abs/scv-$ver-$platform"; fi
  cp -R "$pair/." "$bundle/perception/dist/"
  pack_offline lite
  pack_offline full -tags full
done
echo "pack: wrote offline bundles and install.sh in $outdir/"
if $offline_only; then exit 0; fi

# Stage the whitelisted runtime sources (exclusion by construction:
# every entry below is an explicit whitelist pick).
cp perception/perceive.py "$stage/perceive.py"
for dir in analyzer loader graphmcp; do
  # bsdtar/GNU-tar pipe; the excludes guard the analyzer dev tree
  # (.venv, __pycache__) and stray .DS_Store from entering the copy.
  tar -C perception \
    --exclude='.venv' --exclude='.venv/*' \
    --exclude='__pycache__' --exclude='__pycache__/*' \
    --exclude='.DS_Store' \
    -cf - "$dir" | tar -C "$stage" -xf -
done
for manifest in perception/adapters/*/MANIFEST.json; do
  adapter=$(basename "$(dirname "$manifest")")
  mkdir -p "$stage/adapters/$adapter"
  cp "$manifest" "$stage/adapters/$adapter/MANIFEST.json"
done

# The runtime tarball is cut from the staged whitelist (explicit
# top-level list again — nothing else in $stage ships).
tar -C "$stage" -czf "$outdir_abs/perception-runtime-$ver.tar.gz" \
  perceive.py analyzer loader graphmcp adapters docgen dist

# In-checkout docgen mirror (see disposition note above).
mirror_docgen perception/docgen

echo "pack: wrote $outdir/perception-runtime-$ver.tar.gz and engine binaries in $outdir/"
