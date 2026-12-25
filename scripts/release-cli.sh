#!/usr/bin/env bash
# Build standalone mallowen-cli binaries for GitHub Releases.
#
# The desktop app's Settings -> Agent "Install CLI" button downloads
# https://github.com/ArkURL/Mallowen/releases/latest/download/mallowen-cli-<os>-<arch>,
# so the built assets must be attached to a published release.
#
# Usage:
#   scripts/release-cli.sh
#   scripts/release-cli.sh --upload v0.4.0
#   scripts/release-cli.sh --upload latest
#   scripts/release-cli.sh --targets darwin/arm64,darwin/amd64,linux/amd64
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$root"

out="dist"
upload=""
targets=("darwin/arm64" "darwin/amd64")

usage() {
  cat <<'EOF'
Build standalone mallowen-cli binaries into dist/.

Options:
  --upload <tag>       Upload binaries and checksums with `gh release upload`.
                       Use "latest" to resolve the latest release tag.
  --targets <list>     Comma-separated os/arch targets.
                       Default: darwin/arm64,darwin/amd64
  --out <dir>          Output directory. Default: dist
  -h, --help           Show this help.
EOF
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --upload)
      [[ $# -ge 2 ]] || { echo "--upload needs a release tag" >&2; exit 2; }
      upload="$2"
      shift 2
      ;;
    --targets)
      [[ $# -ge 2 ]] || { echo "--targets needs a list" >&2; exit 2; }
      IFS=',' read -r -a targets <<< "$2"
      shift 2
      ;;
    --out)
      [[ $# -ge 2 ]] || { echo "--out needs a directory" >&2; exit 2; }
      out="$2"
      shift 2
      ;;
    -h|--help)
      usage
      exit 0
      ;;
    *)
      echo "unknown flag: $1" >&2
      usage >&2
      exit 2
      ;;
  esac
done

mkdir -p "$out"
sums="$out/mallowen-cli-SHA256SUMS"
: > "$sums"
built=()

for target in "${targets[@]}"; do
  os="${target%%/*}"
  arch="${target##*/}"
  if [[ "$os" == "$target" || -z "$os" || -z "$arch" ]]; then
    echo "invalid target: $target (want os/arch)" >&2
    exit 2
  fi
  name="mallowen-cli-$os-$arch"
  path="$out/$name"
  echo "building $name"
  CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" \
    go build -trimpath -ldflags="-s -w" -o "$path" ./cmd/mallowen-cli
  built+=("$path")
  if command -v shasum >/dev/null 2>&1; then
    (cd "$out" && shasum -a 256 "$name") >> "$sums"
  else
    (cd "$out" && sha256sum "$name") >> "$sums"
  fi
done

echo "wrote $sums"
if [[ -n "$upload" ]]; then
  tag="$upload"
  if [[ "$tag" == "latest" ]]; then
    tag="$(gh release view --json tagName -q .tagName)"
  fi
  gh release upload "$tag" "${built[@]}" "$sums" --clobber
  echo "uploaded to release $tag"
fi
