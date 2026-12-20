#!/usr/bin/env bash
# Offline COMPILE-ONLY regression check. Never executes a Linux binary.
set -euo pipefail
cd "$(dirname "$0")/.."
export GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local CGO_ENABLED=0 GOOS=linux
out=$(mktemp -d "${TMPDIR:-/tmp}/lsp-trace-linux-build.XXXXXX")
trap 'rm -rf "$out"' EXIT
for arch in arm64 amd64; do
  export GOARCH="$arch"
  printf 'COMPILE ONLY: linux/%s inventory packages and commands\n' "$arch"
  go test ./internal/inventorysuccessor ./internal/applicationinventory ./cmd/lsp-trace ./cmd/lsp-trace-mcp -run '^$' -exec=true
  go build -o "$out/lsp-trace-$arch" ./cmd/lsp-trace
  go build -o "$out/lsp-trace-mcp-$arch" ./cmd/lsp-trace-mcp
done
