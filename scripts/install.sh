#!/usr/bin/env bash
# Use a trusted release's install.sh and checksum sidecar. No network by default.
set -euo pipefail
export LC_ALL=C COPYFILE_DISABLE=1
umask 077
die() { echo "install: $*" >&2; exit 1; }
usage() {
  echo 'Usage: bash install.sh --offline PATH.tar.gz   (requires PATH.tar.gz.sha256)
       bash install.sh --online vX.Y.Z [lite|full]   (default: lite)
Destination: $SCV_HOME (default: ~/.scv)'
}

case $(uname -s) in
  Linux) os=linux ;;
  Darwin) os=darwin ;;
  *) die "unsupported operating system" ;;
esac
case $(uname -m) in
  x86_64|amd64) arch=amd64 ;;
  arm64|aarch64) arch=arm64 ;;
  *) die "unsupported architecture" ;;
esac
platform="$os-$arch"
case ${1:-} in
  --online)
    [[ $# -eq 2 || $# -eq 3 ]] || die 'expected a release tag and optional variant'
    [[ $2 =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]] || die 'expected vX.Y.Z'
    variant=${3-lite}
    [[ $variant == lite || $variant == full ]] || die 'expected lite or full'
    name="scv-$2-$platform-offline-$variant.tar.gz"
    url="https://github.com/ProjAnvil/SCV/releases/download/$2/$name"
    ;;
  --offline)
    [[ $# -eq 2 ]] || die 'expected local archive path'
    name=${2##*/}
    [[ $name =~ ^scv-v[0-9]+\.[0-9]+\.[0-9]+-$platform-offline-(lite|full)\.tar\.gz$ ]] ||
      die "expected a $platform offline release archive"
    ;;
  -h|--help) usage; exit 0 ;;
  *) usage >&2; exit 2 ;;
esac

dest=${SCV_HOME:-"$HOME/.scv"}
mkdir -p "$dest"
dest=$(cd "$dest" && pwd -P)
[[ $dest != / ]] || die 'SCV_HOME must not be the filesystem root'
stage="$dest/.install-$$-$RANDOM"
mkdir "$stage"
trap 'rm -rf "$stage"' EXIT
if [[ $1 == --online ]]; then
  curl -fsSL -o "$stage/$name" "$url"
  curl -fsSL -o "$stage/$name.sha256" "$url.sha256"
else
  cp -- "$2" "$2.sha256" "$stage/"
fi
cd "$stage"
if command -v sha256sum >/dev/null; then
  actual=$(sha256sum "$name")
else
  actual=$(shasum -a 256 "$name")
fi
[[ $actual == "$(<"$name.sha256")" ]] || die "SHA256 mismatch: $name"

# Bundles have only regular files, never links or explicit directory entries.
tar -tvzf "$name" | awk 'substr($0,1,1)!="-" {exit 1}' || die 'unexpected archive entry type'
tar -tzf "$name" > entries
[[ -z $(sort entries | uniq -d) ]] || die 'duplicate archive entry'
while IFS= read -r file; do
  case "$file" in
    bin/scv|perception/dist/scv-perception|perception/dist/loader/perception-loader|perception/dist/graphmcp/scv-graph-mcp) ;;
    *) [[ $file =~ ^perception/docgen/(en|zh-cn)/(project-analyzer|[A-Za-z0-9_-]+\.template)\.md$ ]] ||
         die "unexpected archive entry: $file" ;;
  esac
done < entries
mkdir payload
tar -xzf "$name" -C payload --no-same-owner --no-same-permissions
for file in bin/scv perception/dist/{scv-perception,loader/perception-loader,graphmcp/scv-graph-mcp}; do
  [[ -s payload/$file && -x payload/$file ]] || die "missing executable: $file"
done
for lang in en zh-cn; do
  for file in payload/perception/docgen/"$lang"/{project-analyzer.md,*.template.md}; do
    [[ -s $file ]] || die "missing asset: $file"
  done
done

# Preflight every destination before replacing files, preserving unrelated state.
while IFS= read -r file; do
  path="$dest/$file"
  [[ ! -L $path && ( ! -e $path || -f $path ) ]] || die "invalid destination: $path"
  while [[ ${path%/*} != "$dest" ]]; do
    path=${path%/*}
    [[ ! -L $path && ( ! -e $path || -d $path ) ]] || die "invalid directory: $path"
  done
done < entries
while IFS= read -r file; do
  mkdir -p "$dest/${file%/*}"
  mv -f "payload/$file" "$dest/$file"
done < entries
echo "Installed $name. Add $dest/bin to PATH."
