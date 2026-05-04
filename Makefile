.PHONY: build server client test web-build clean cross

VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)

build: server client

server:
	go build -ldflags "-s -w -X main.version=$(VERSION)" -o bin/gotunnel-server ./cmd/server

client:
	go build -ldflags "-s -w -X main.version=$(VERSION)" -o bin/gotunnel-client ./cmd/client

test:
	go test -race -coverprofile=coverage.out ./...

web-build:
	cd web && npm ci && npm run build

clean:
	rm -rf bin/ coverage.out web/dist dist/cross

# Cross-compile (Git Bash / MSYS / Linux / macOS)
cross:
	bash scripts/build-cross.sh
