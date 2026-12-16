VERSION ?= $(shell git describe --tags --always --dirty)
COMMIT  ?= $(shell git rev-parse --short HEAD)
DATE    ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
PKG     := github.com/ibrahimsn98/artio/internal/buildinfo
LDFLAGS := -s -w -X $(PKG).Version=$(VERSION) -X $(PKG).Commit=$(COMMIT) -X $(PKG).Date=$(DATE)

.PHONY: test lint build gen

test:
	go test -race ./...

lint:
	golangci-lint run

build:
	CGO_ENABLED=0 go build -ldflags "$(LDFLAGS)" -o bin/artio ./cmd/artio

# Filled in Task 19 (oapi-codegen).
gen:
	@echo "gen: not configured yet"
