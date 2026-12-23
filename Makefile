.PHONY: help setup setup-backend setup-frontend dev-backend dev-frontend run-host build build-backend build-frontend test vet typecheck clean

CORE_DIR := core
WEB_DIR := web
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

setup-frontend: ## Install Next.js frontend dependencies with Bun (web/)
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

test: ## Run Go tests with race detector
	cd $(CORE_DIR) && go test -race -v ./...

vet: ## Run go vet on core/
	cd $(CORE_DIR) && go vet ./...

typecheck: ## Run TypeScript typecheck on web/
	cd $(WEB_DIR) && bunx tsc --noEmit

clean: ## Remove build artifacts (core/bin and web/.next)
	rm -rf $(BIN_DIR) $(WEB_DIR)/.next $(WEB_DIR)/out
