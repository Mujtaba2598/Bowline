#!/usr/bin/env bash
set -euo pipefail
echo "Running gofmt..."
gofmt -l .
echo "Running go vet..."
go vet ./...
echo "Running tests..."
go test ./...
echo "Dependency verification (manual):"
echo "  go mod verify"
echo "  go list -m all"