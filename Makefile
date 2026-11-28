VERSION ?= dev
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo none)
DATE    ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ 2>/dev/null || echo unknown)
LDFLAGS := -s -w -X main.version=$(VERSION) -X main.commit=$(COMMIT) -X main.date=$(DATE)

.PHONY: build test lint run

build:
	go build -ldflags "$(LDFLAGS)" -o bin/ ./cmd/mobdev

test:
	go test ./...

lint:
	golangci-lint run ./...

run: build
	./bin/mobdev $(ARGS)
