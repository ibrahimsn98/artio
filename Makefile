VERSION ?= $(shell git describe --tags --always --dirty)
COMMIT  ?= $(shell git rev-parse --short HEAD)
DATE    ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
PKG     := github.com/ibrahimsn98/artio/internal/buildinfo
LDFLAGS := -s -w -X $(PKG).Version=$(VERSION) -X $(PKG).Commit=$(COMMIT) -X $(PKG).Date=$(DATE)

.PHONY: test lint build gen web web-install web-test web-lint demo-home

# The e2e tests run a binary they build themselves, which Go's test cache does
# not track: -count=1 keeps it from repeating an old result.
test:
	go test -race $(shell go list ./... | grep -v /internal/e2e)
	go test -race -count=1 ./internal/e2e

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

# Assemble a home with sample data and a fake codex under DIR, so the UI can be
# served without touching any real tool configuration.
demo-home:
	@test -n "$(DIR)" || { echo "usage: make demo-home DIR=<absolute dir>"; exit 1; }
	ARTIO_DEMO_HOME="$(DIR)" go test ./internal/e2e -run '^TestDemoHome$$' -count=1
	@echo
	@echo "Serve the demo (only the fake codex is on PATH, no real tool runs):"
	@echo "  make build && PATH=$(DIR)/fakebin bin/artio --home $(DIR)/home serve --no-open"
