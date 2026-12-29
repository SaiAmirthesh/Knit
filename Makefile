.PHONY: help setup setup-frontend dev-backend dev-frontend build build-backend build-frontend test vet fmt fmt-check typecheck lint check check-backend check-frontend clean

CORE_DIR := core
WEB_DIR := webui
BIN_DIR := $(CORE_DIR)/bin

help: ## Show available make targets
	@grep -E '^[a-zA-Z_-]+:.*?## ' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[32m%-16s\033[0m %s\n", $$1, $$2}'

setup: setup-frontend ## Install Next.js frontend dependencies with Bun (webui/)

setup-frontend: ## Install Next.js frontend dependencies with Bun (webui/)
	cd $(WEB_DIR) && bun install

dev-backend: ## Run Go WebSocket signaling & E2E relay server on :8080
	cd $(CORE_DIR) && go run ./cmd/server

dev-frontend: ## Run Next.js dev server with Bun on :3000
	cd $(WEB_DIR) && bun run dev

build: build-backend build-frontend ## Build signaling server binary and Next.js static export

build-backend: ## Build Go signaling server binary to core/bin/knit-signal
	@mkdir -p $(BIN_DIR)
	cd $(CORE_DIR) && go build -o bin/knit-signal ./cmd/server

build-frontend: ## Build Next.js production app with Bun
	cd $(WEB_DIR) && bun run build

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

typecheck: ## Run TypeScript typecheck on webui/
	cd $(WEB_DIR) && bunx tsc --noEmit

lint: ## Run ESLint on webui/
	cd $(WEB_DIR) && bun run lint

check-backend: fmt-check vet test build-backend ## Run all backend CI checks

check-frontend: typecheck lint build-frontend ## Run all frontend CI checks

check: check-backend check-frontend ## Run full CI pipeline checks locally

clean: ## Remove build artifacts (core/bin, webui/.next, webui/out)
	rm -rf $(BIN_DIR) $(WEB_DIR)/.next $(WEB_DIR)/out
