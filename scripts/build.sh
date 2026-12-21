#!/usr/bin/env bash
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"

echo "=> gofmt"
gofmt -l cmd internal pkg api

echo "=> go build"
mkdir -p bin
go build -trimpath -o bin/bowline-apiserver ./cmd/bowline-apiserver
go build -trimpath -o bin/bowline-agent ./cmd/bowline-agent
go build -trimpath -o bin/bowlinectl ./cmd/bowlinectl

if command -v npm >/dev/null 2>&1; then
  echo "=> web build"
  (cd web && npm ci && npm run build)
else
  echo "=> npm not found; skipping dashboard build (CLI and API still work)"
fi

echo "=> built: $(ls bin)"
