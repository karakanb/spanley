#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
version=${1:?version without v}
[[ "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+(-rc\.[0-9]+)?$ ]] || exit 2
out="$PWD/dist/$version"
mkdir -p "$out"
for target in darwin-arm64 darwin-amd64 linux-amd64 linux-arm64 windows-amd64; do
  asset="spanley-$version-$target"
  if [[ $target == windows-* ]]; then asset+=.exe; fi
  (cd client && CGO_ENABLED=0 GOOS="${target%-*}" GOARCH="${target#*-}" \
    go build -trimpath -buildvcs=false -ldflags="-s -w -X main.Version=$version -X github.com/karakanb/spanley/client/internal/telemetry.Key=${SPANLEY_TELEMETRY_KEY:-}" -o "$out/$asset" ./cmd/spanley)
done
helm package charts/spanley -d "$out" --version "$version" --app-version "$version"
helm template verify "$out/spanley-$version.tgz" > "$out/rendered.yaml"
grep -Fq "ghcr.io/karakanb/spanley:v$version\"" "$out/rendered.yaml"
rm "$out/rendered.yaml"
cp LICENSE NOTICE "$out"
(cd "$out" && shasum -a 256 spanley-* LICENSE NOTICE > SHA256SUMS && shasum -a 256 -c SHA256SUMS)
