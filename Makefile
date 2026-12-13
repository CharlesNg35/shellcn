.PHONY: help install build build-go build-agent build-live-fakes build-web ensure-web-dist test test-web test-e2e live-e2e test-cover lint lint-go lint-web fmt format fmt-go fmt-web fmt-check fmt-check-go fmt-check-web install-gofumpt install-golangci-lint change changelog-preview changelog-release tidy run dev dev-web dev-site dev-api dev-server clean tools proto

BIN_DIR ?= bin
APP_NAME ?= shellcn
PKG ?= ./cmd/... ./internal/... ./plugins/... ./test/...
SDK_DIR := sdk
WEB_DIR := web
WEB_DIST := $(WEB_DIR)/dist
SITE_DIR := site
VERSION ?= $(shell git describe --tags --exact-match 2>/dev/null || echo v0.1.0-dev)
GO_LDFLAGS ?= -s -w -X main.version=$(VERSION)
GO_SOURCE_DIRS := cmd internal plugins sdk test
# Must match the gofumpt bundled in the pinned golangci-lint (v2.12 → v0.9.2), or fmt and lint disagree.
GOFUMPT_VERSION ?= v0.12.0
GOLANGCI_LINT_VERSION ?= v2.16.0
CHANGIE_VERSION ?= v1.27.0
CHANGIE := go run github.com/miniscruff/changie@$(CHANGIE_VERSION)

help:
	@echo "ShellCN — make targets"
	@echo ""
	@echo "  build       Build frontend + embed + Go binary ($(BIN_DIR)/$(APP_NAME))"
	@echo "  build-web   Build the frontend (web/dist)"
	@echo "  build-go    Build the Go binary (embeds web/dist)"
	@echo "  test        Run frontend + Go tests"
	@echo "  live-e2e    Real-backend e2e on a docker slot (SLOT=9 PROFILES=\"shell sql\"|all SHARD=1/2)"
	@echo "  lint        Lint frontend + Go"
	@echo "  fmt         Format frontend + Go"
	@echo "  format      Alias for fmt"
	@echo "  fmt-check   Fail if fmt would change anything (CI)"
	@echo "  dev         Run API + web dev servers concurrently"
	@echo "  dev-api     Run the Go API (--dev) with live reload"
	@echo "  dev-web     Run the Vite dev server"
	@echo "  dev-site    Run the landing-site dev server (site/, http://localhost:5175)"
	@echo "  install     Install Go + frontend dependencies"
	@echo "  proto       Generate plugin protobuf stubs (buf generate)"
	@echo "  change      Add a changelog fragment for the SDK or the gateway (.changes/unreleased/)"
	@echo "  changelog-release  Fold fragments into a changelog (PROJECT=sdk|gateway RELEASE=vX.Y.Z|auto)"
	@echo "  tools       Install dev tools (wgo, gofumpt, golangci-lint, buf, protoc-gen-go*)"
	@echo "  clean       Remove build artifacts"

install:
	@go mod download
	@cd $(WEB_DIR) && pnpm install --frozen-lockfile

build: build-web build-go

build-web:
	@echo "Building frontend..."
	@if [ ! -d "$(WEB_DIR)/node_modules" ]; then cd $(WEB_DIR) && pnpm install --frozen-lockfile; fi
	@cd $(WEB_DIR) && pnpm build && pnpm size
	@echo "✓ Frontend built at $(WEB_DIST)"

ensure-web-dist:
	@if [ ! -f "$(WEB_DIST)/index.html" ]; then $(MAKE) build-web; fi

build-go:
	@echo "Building Go binary..."
	@mkdir -p $(BIN_DIR)
	@CGO_ENABLED=0 go build -ldflags "$(GO_LDFLAGS)" -o $(BIN_DIR)/$(APP_NAME) ./cmd/server
	@echo "✓ Binary at $(BIN_DIR)/$(APP_NAME)"

build-agent:
	@mkdir -p $(BIN_DIR)
	@CGO_ENABLED=0 go build -ldflags "$(GO_LDFLAGS)" -o $(BIN_DIR)/$(APP_NAME)-agent ./cmd/agent
	@echo "✓ Agent at $(BIN_DIR)/$(APP_NAME)-agent"

build-live-fakes:
	@mkdir -p $(BIN_DIR)
	@CGO_ENABLED=0 go build -o $(BIN_DIR)/pvefake ./test/live/pvefake
	@echo "✓ Live fakes at $(BIN_DIR)/pvefake"

test: test-web test-e2e ensure-web-dist
	@echo "Running Go tests..."
	@go test -race $(PKG)
	@cd $(SDK_DIR) && go test -race ./...

test-web:
	@echo "Running frontend type-check and unit tests..."
	@cd $(WEB_DIR) && pnpm type-check && pnpm test:unit

test-e2e:
	@echo "Running frontend e2e tests..."
	@cd $(WEB_DIR) && pnpm test:e2e

SLOT ?= 9
PROFILES ?= shell sql
SHARD ?=

live-e2e: build build-agent
	@test/live/run.sh $(SLOT) "$(PROFILES)" $(if $(SHARD),--shard=$(SHARD))

test-cover:
	@go test -coverprofile=coverage.out $(PKG)

lint: lint-web lint-go

lint-go:
	@echo "Linting Go..."
	@if command -v golangci-lint >/dev/null 2>&1; then golangci-lint run $(PKG) && (cd $(SDK_DIR) && golangci-lint run ./...); else echo "golangci-lint not found; using go vet"; go vet $(PKG) && (cd $(SDK_DIR) && go vet ./...); fi

lint-web:
	@echo "Linting frontend..."
	@cd $(WEB_DIR) && pnpm lint && pnpm lint:dup

fmt: fmt-web fmt-go

format: fmt

fmt-go:
	@if command -v gofumpt >/dev/null 2>&1; then gofumpt -w $(GO_SOURCE_DIRS); elif command -v golangci-lint >/dev/null 2>&1; then golangci-lint fmt $(GO_SOURCE_DIRS); else gofmt -w $(GO_SOURCE_DIRS); fi

fmt-web:
	@cd $(WEB_DIR) && pnpm format

# fmt-check fails when `make fmt` would change anything (CI runs it).
fmt-check: fmt-check-web fmt-check-go

fmt-check-go:
	@if ! command -v gofumpt >/dev/null 2>&1; then echo "gofumpt not found (run 'make tools')"; exit 1; fi
	@out=$$(gofumpt -l $(GO_SOURCE_DIRS)); if [ -n "$$out" ]; then echo "Go files need 'make fmt':"; echo "$$out"; exit 1; fi

fmt-check-web:
	@cd $(WEB_DIR) && pnpm format:check

change:
	@$(CHANGIE) new

changelog-preview:
	@$(CHANGIE) merge --dry-run --include-unreleased "## Unreleased"

changelog-release:
	@test -n "$(PROJECT)" -a -n "$(RELEASE)" || { echo "usage: make changelog-release PROJECT=sdk|gateway RELEASE=vX.Y.Z|auto"; exit 1; }
	@$(CHANGIE) batch $(RELEASE) --project $(PROJECT) && $(CHANGIE) merge

tidy:
	@go mod tidy

run: build-go
	@$(BIN_DIR)/$(APP_NAME)

dev:
	@node scripts/dev.mjs

dev-api:
	@if command -v wgo >/dev/null 2>&1; then wgo run ./cmd/server --dev; else echo "wgo not found (run 'make tools'); running without live reload"; go run ./cmd/server --dev; fi

dev-server: dev-api

dev-web:
	@cd $(WEB_DIR) && pnpm dev

dev-site:
	@if [ ! -d "$(SITE_DIR)/node_modules" ]; then cd $(SITE_DIR) && pnpm install; fi
	@cd $(SITE_DIR) && pnpm dev

husky: tidy fmt lint test build
	@echo "✓ husky pre-commit checks passed" 

clean:
	@rm -rf $(BIN_DIR) coverage.out $(WEB_DIST) tmp
	@echo "✓ cleaned"

tools:
	@go install github.com/bokwoon95/wgo@latest
	@$(MAKE) --no-print-directory install-gofumpt
	@$(MAKE) --no-print-directory install-golangci-lint
	@go install github.com/bufbuild/buf/cmd/buf@latest
	@go install google.golang.org/protobuf/cmd/protoc-gen-go@latest
	@go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@latest

install-gofumpt:
	@go install mvdan.cc/gofumpt@$(GOFUMPT_VERSION)

# The binary release, as golangci-lint recommends over go install.
install-golangci-lint:
	@curl -sSfL https://golangci-lint.run/install.sh | sh -s -- -b "$$(go env GOPATH)/bin" $(GOLANGCI_LINT_VERSION)

proto:
	@echo "Generating plugin protobuf stubs..."
	@cd $(SDK_DIR) && buf generate
	@echo "✓ stubs at sdk/gen"
