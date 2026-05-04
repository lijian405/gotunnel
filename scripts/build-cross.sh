#!/usr/bin/env bash
# Multi-platform cross-build for gotunnel-server and gotunnel-client.
# Requires: Go 1.21+ on PATH, CGO disabled (pure Go).
#
# Usage:
#   ./scripts/build-cross.sh
#   VERSION=v1.0.0 OUT=dist/cross ./scripts/build-cross.sh

set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

VERSION="${VERSION:-$(git describe --tags --always --dirty 2>/dev/null || echo dev)}"
OUT="${OUT:-dist/cross}"
LDFLAGS="-s -w -X main.version=${VERSION}"

platforms=(
  linux/amd64
  linux/arm64
  darwin/amd64
  darwin/arm64
  windows/amd64
  windows/arm64
)

mkdir -p "$OUT"

echo "version=$VERSION output=$OUT"
for p in "${platforms[@]}"; do
  GOOS="${p%%/*}"
  GOARCH="${p#*/}"
  ext=""
  if [[ "$GOOS" == "windows" ]]; then
    ext=".exe"
  fi

  echo "==> server $GOOS/$GOARCH"
  CGO_ENABLED=0 GOOS="$GOOS" GOARCH="$GOARCH" go build -trimpath \
    -ldflags "$LDFLAGS" \
    -o "$OUT/gotunnel-server_${GOOS}_${GOARCH}${ext}" \
    ./cmd/server

  echo "==> client $GOOS/$GOARCH"
  CGO_ENABLED=0 GOOS="$GOOS" GOARCH="$GOARCH" go build -trimpath \
    -ldflags "$LDFLAGS" \
    -o "$OUT/gotunnel-client_${GOOS}_${GOARCH}${ext}" \
    ./cmd/client
done

echo "done: $OUT"
