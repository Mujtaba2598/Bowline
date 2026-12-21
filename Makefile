# Bowline build targets
VERSION ?= 0.1.0-dev
MODULE  := github.com/Mujtaba2598/Bowline
LDFLAGS := -X $(MODULE)/pkg/version.Version=$(VERSION) -s -w

.PHONY: all build build-go build-web fmt vet test test-race clean dev e2e

all: build

build: build-go build-web

build-go:
	mkdir -p bin
	go build -trimpath -ldflags "$(LDFLAGS)" -o bin/bowline-apiserver ./cmd/bowline-apiserver
	go build -trimpath -ldflags "$(LDFLAGS)" -o bin/bowline-agent ./cmd/bowline-agent
	go build -trimpath -ldflags "$(LDFLAGS)" -o bin/bowlinectl ./cmd/bowlinectl

build-web:
	cd web && npm ci && npm run build

fmt:
	gofmt -l cmd internal pkg api

vet:
	go vet ./...

test:
	go test ./...

test-race:
	go test -race ./...

web-test:
	cd web && npm run typecheck && npm run lint && npm test && npm run build

clean:
	rm -rf bin web/dist coverage.out coverage.html

dev:
	./scripts/dev.sh

e2e:
	./scripts/e2e.sh
