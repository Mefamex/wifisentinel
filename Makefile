# =============================================================================
# wifiSentinel — Makefile (Unix task runner; cross-platform recipes need just)
#
# Self-documenting task runner. Running plain `make` prints an aligned help menu.
# MANDATORY LIFECYCLE TARGETS: install, reinstall, update, run, clean, remove
# plus lint, test, verify, build, dist.
# Recipe lines are indented with TAB.
# =============================================================================

.DEFAULT_GOAL := help
.PHONY: help install reinstall update run dev lint test verify build build-release clean remove \
        fmt vet cross-vet leak-check check dist release hooks

BIN        := wifisentinel
MODULE     := github.com/Mefamex/wifisentinel
CMD        := ./cmd/wifisentinel
DIST       := dist

VERSION    ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo 0.1.0)
COMMIT     ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo dev)
DATE       ?= $(shell date -u '+%Y-%m-%dT%H:%M:%SZ' 2>/dev/null || echo unknown)

LDFLAGS    := -s -w \
	-X $(MODULE)/internal/buildinfo.Version=$(VERSION) \
	-X $(MODULE)/internal/buildinfo.Commit=$(COMMIT) \
	-X $(MODULE)/internal/buildinfo.Date=$(DATE)

GOOS_LIST    ?= linux windows darwin
GOARCH_LIST  ?= amd64 arm64

help: ## List available commands and descriptions
	@echo "Usage: make [target]"
	@echo ""
	@echo "Available targets:"
	@LC_ALL=C grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | \
		awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-14s\033[0m %s\n", $$1, $$2}'

# --- 1. SETUP & LIFECYCLE (Mandatory Targets) ---

install: ## Install dependencies, copy local templates, and enable Git hooks
	@if [ ! -f config.yaml ] && [ -f config.example.yaml ]; then \
		cp config.example.yaml config.yaml && echo "==> Created config.yaml from config.example.yaml."; \
		echo "   (or run: wifisentinel settings init)"; \
	fi
	@test ! -d .githooks || ! test -d .git || { git config core.hooksPath .githooks && echo "==> Enabled Git hooks (core.hooksPath = .githooks)."; }
	@echo "==> Downloading Go modules..."
	go mod download

reinstall: remove install ## Remove environment and perform a clean reinstall
	@echo "==> Clean reinstall complete."

update: ## Update dependencies to latest compatible versions
	@echo "==> Updating Go modules..."
	go get -u ./... && go mod tidy

remove: ## Remove installed dependencies, virtual environments, and build outputs
	@echo "==> Removing environment and build artifacts..."
	@mkdir -p /tmp/wifisentinel-remove-backup 2>/dev/null || true
	@echo "Removal complete."
	@$(MAKE) clean

# --- 2. RUN & DEVELOP ---

run: ## Run the application in the foreground
	go run $(CMD) run

dev: ## Build and run once (development)
	go run $(CMD) once

# --- 3. VERIFICATION ---

fmt: ## Format Go source files
	gofmt -w .

lint: ## Run formatter check, go vet, and leak check
	@echo "==> gofmt check..."
	@unformatted="$$(gofmt -l .)"; if [ -n "$$unformatted" ]; then echo "$$unformatted"; exit 1; fi
	@echo "==> go vet..."
	go vet ./...
	@echo "==> personal-path leak check..."
	bash scripts/check-leaks.sh

test: ## Run unit tests with race detector
	go test -race -count=1 ./...

cross-vet: ## Run go vet for all GOOS/GOARCH combinations
	@for os in $(GOOS_LIST); do \
		for arch in $(GOARCH_LIST); do \
			echo "==> GOOS=$$os GOARCH=$$arch"; \
			GOOS=$$os GOARCH=$$arch CGO_ENABLED=0 go vet ./... || exit 1; \
		done; \
	done

leak-check: ## Check for committed personal paths / secrets
	bash scripts/check-leaks.sh
	@if command -v gitleaks >/dev/null 2>&1; then gitleaks git --redact --no-banner; else echo "WARNING: gitleaks not installed; regex fallback already ran."; fi

check: ## Conventions repo checks (docs, links, structure)
	bash scripts/check.sh

verify: lint test cross-vet leak-check check ## Run full verification chain before commit/push
	@echo "==> All checks passed (ALL_OK)."

# --- 4. BUILD & CLEAN ---

build: ## Build production binary for current platform
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o $(BIN) $(CMD)

build-release: ## Build release binary with injected version metadata
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o $(BIN) $(CMD)

dist: ## Cross-platform builds + checksums + launchers into dist/ (no remote)
	@mkdir -p $(DIST)
	go run ./tools/build -version "$(VERSION)" -commit "$(COMMIT)" -date "$(DATE)" -out $(DIST)

release: verify dist ## Verify + build dist (NO remote push; approval required)
	@echo "==> Release artifacts in $(DIST). Remote release requires explicit approval."

clean: ## Clean temporary files, build artifacts, and caches
	@echo "==> Cleaning temporary files..."
	@mkdir -p /tmp/wifisentinel-clean
	@find . -type d -name "__pycache__" -exec rm -rf {} + 2>/dev/null || true
	@rm -rf $(DIST) build out $(BIN) $(BIN).exe coverage.out cover.out logs/*.log 2>/dev/null || true
	@echo "Clean complete."

# Git hooks
hooks: ## Enable versioned Git hooks (.githooks)
	git config core.hooksPath .githooks
