VERSION ?= $(shell git describe --tags --always --dirty)
COMMIT  ?= $(shell git rev-parse --short HEAD)
DATE    ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
PKG     := github.com/ibrahimsn98/artio/internal/buildinfo
LDFLAGS := -s -w -X $(PKG).Version=$(VERSION) -X $(PKG).Commit=$(COMMIT) -X $(PKG).Date=$(DATE)

.PHONY: test lint build gen web web-install web-test web-lint

test:
	go test -race ./...

lint:
	golangci-lint run

build: web
	CGO_ENABLED=0 go build -ldflags "$(LDFLAGS)" -o bin/artio ./cmd/artio

gen: web-install
	go tool oapi-codegen -config api/oapi-codegen.models.yaml api/openapi.yaml
	go tool oapi-codegen -config api/oapi-codegen.server.yaml api/openapi.yaml
	pnpm --dir web gen:api

web-install:
	pnpm --dir web install --frozen-lockfile

# vite.config.ts restores the tracked web/dist/.gitkeep after each build.
web: web-install
	pnpm --dir web build

web-test: web-install
	pnpm --dir web test

web-lint: web-install
	pnpm --dir web lint
