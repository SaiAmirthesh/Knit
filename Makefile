.PHONY: help setup setup-backend setup-frontend dev-backend dev-frontend run-host build build-backend build-frontend build-single test vet fmt fmt-check typecheck cross-build check check-backend check-frontend clean

CORE_DIR := core
WEB_DIR := webui
BIN_DIR := $(CORE_DIR)/bin
BIN_PATH := $(BIN_DIR)/knit

BRIDGE_ADDR ?= 127.0.0.1:8787
HOST_IP ?=
HOST_PORT ?= 9443

help: ## Show available make targets
	@grep -E '^[a-zA-Z_-]+:.*?## ' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[32m%-16s\033[0m %s\n", $$1, $$2}'

setup: setup-backend setup-frontend ## Set up both Go backend and Next.js frontend

setup-backend: ## Prepare Go backend (core/)
	cd $(CORE_DIR) && go mod download && go vet ./...

setup-frontend: ## Install Next.js frontend dependencies with Bun (webui/)
	cd $(WEB_DIR) && bun install

dev-backend: ## Run local Go HTTP+SSE bridge (default 127.0.0.1:8787)
	cd $(CORE_DIR) && go run ./cmd/Knit web --listen $(BRIDGE_ADDR)

dev-frontend: ## Run Next.js dev server with Bun
	cd $(WEB_DIR) && bun run dev

run-host: ## Start CLI host (override HOST_IP / HOST_PORT if needed)
	cd $(CORE_DIR) && go run ./cmd/Knit host $(if $(HOST_IP),--host $(HOST_IP),) --port $(HOST_PORT)

build: build-backend build-frontend ## Build backend binary and frontend production bundle

build-backend: ## Build Go binary to core/bin/knit
	@mkdir -p $(BIN_DIR)
	cd $(CORE_DIR) && go build -o bin/knit ./cmd/Knit

build-frontend: ## Build Next.js production app with Bun
	cd $(WEB_DIR) && bun run build

build-single: build-frontend ## Build single self-contained binary with embedded Web UI
	@mkdir -p $(CORE_DIR)/internal/bridge/dist $(BIN_DIR)
	@find $(CORE_DIR)/internal/bridge/dist -mindepth 1 ! -name '.gitkeep' -exec rm -rf {} +
	@cp -r $(WEB_DIR)/out/* $(CORE_DIR)/internal/bridge/dist/
	@find $(CORE_DIR)/internal/bridge/dist -name '*:Zone.Identifier' -delete
	cd $(CORE_DIR) && go build -o bin/knit ./cmd/Knit

test: ## Run Go tests with race detector
	cd $(CORE_DIR) && go test -race -v ./...

vet: ## Run go vet on core/
	cd $(CORE_DIR) && go vet ./...

fmt: ## Format Go files with gofmt
	cd $(CORE_DIR) && gofmt -w .

fmt-check: ## Verify Go files are gofmt-formatted
	@unformatted=$$(cd $(CORE_DIR) && gofmt -l .); \
	if [ -n "$$unformatted" ]; then \
		echo "Unformatted Go files (run 'make fmt'):"; \
		echo "$$unformatted"; \
		exit 1; \
	fi

cross-build: ## Cross-compile Go core for Linux, macOS, and Windows (no CGo)
	cd $(CORE_DIR) && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build ./...
	cd $(CORE_DIR) && CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build ./...
	cd $(CORE_DIR) && CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build ./...

typecheck: ## Run TypeScript typecheck on webui/
	cd $(WEB_DIR) && bunx tsc --noEmit

check-backend: fmt-check vet test build-backend cross-build ## Run all backend CI checks

check-frontend: typecheck build-frontend ## Run all frontend CI checks (uses installed node_modules)

check: check-backend check-frontend ## Run full CI pipeline checks locally before pushing

clean: ## Remove build artifacts (core/bin, webui/.next, embedded UI dist)
	rm -rf $(BIN_DIR) $(WEB_DIR)/.next $(WEB_DIR)/out
	find $(CORE_DIR)/internal/bridge/dist -mindepth 1 ! -name '.gitkeep' -exec rm -rf {} +
