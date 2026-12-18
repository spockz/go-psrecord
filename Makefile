# Standard Go Makefile for go-psrecord
SHELL := /bin/bash
.SHELLFLAGS := -eu -o pipefail -c

GOLANGCI_LINT ?= golangci-lint
BIN_DIR := bin
BINARY := $(BIN_DIR)/psrecord

.DEFAULT_GOAL := check

## ---------------------------------------------------------
## Check targets
## ---------------------------------------------------------
.PHONY: check
check: lint test ## Run automatic fixes, linting, and tests

## ---------------------------------------------------------
## Dependencies & Tooling
## ---------------------------------------------------------
.PHONY: tools
tools: ## Install Go development tools (golangci-lint, gofumpt, goimports, govulncheck)
	@echo "==> Installing development tools..."
	go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@latest
	go install mvdan.cc/gofumpt@latest
	go install golang.org/x/tools/cmd/goimports@latest
	go install golang.org/x/vuln/cmd/govulncheck@latest

## ---------------------------------------------------------
## Formatting, Refactoring & Imports
## ---------------------------------------------------------
.PHONY: fix
fix: lint-fix ## Apply automatic Go fixes, modernizations, and formatting
	@echo "==> Running go fix..."
	go fix ./...
	@$(MAKE) fmt-go

.PHONY: lint-fix
lint-fix: ## Apply unambiguous fixes supplied by golangci-lint
	@echo "==> Applying Go linter fixes..."
	@if command -v "$(GOLANGCI_LINT)" >/dev/null 2>&1; then \
		"$(GOLANGCI_LINT)" run --fix ./...; \
	else \
		echo "$(GOLANGCI_LINT) not installed. Run 'make tools'."; \
		exit 1; \
	fi

.PHONY: fmt
fmt: fix ## Format Go source code and apply automatic fixes

.PHONY: fmt-go
fmt-go: ## Format Go source code and optimize imports without lint fixes
	@echo "==> Formatting code..."
	@if command -v gofumpt >/dev/null 2>&1; then \
		gofumpt -w cmd internal; \
	else \
		go fmt ./...; \
	fi
	@if command -v goimports >/dev/null 2>&1; then \
		module_path="$$(go list -m)"; \
		goimports -w -local "$$module_path" cmd internal; \
	fi

.PHONY: tidy
tidy: fmt ## Ensure dependencies match source code
	@echo "==> Tidying go.mod and go.sum..."
	go mod tidy

## ---------------------------------------------------------
## Linting and Static Analysis
## ---------------------------------------------------------
.PHONY: lint
lint: tidy ## Run golangci-lint and go vet after automatic fixes
	@echo "==> Running golangci-lint..."
	@if command -v "$(GOLANGCI_LINT)" >/dev/null 2>&1; then \
		"$(GOLANGCI_LINT)" run ./...; \
	else \
		echo "$(GOLANGCI_LINT) not installed. Run 'make tools'."; \
		exit 1; \
	fi
	@echo "==> Running go vet..."
	go vet ./...

.PHONY: vuln
vuln: ## Run govulncheck vulnerability scanning
	@echo "==> Running govulncheck..."
	@if command -v govulncheck >/dev/null 2>&1; then \
		govulncheck ./...; \
	else \
		echo "govulncheck not installed. Run 'make tools'."; \
		exit 1; \
	fi

## ---------------------------------------------------------
## Testing
## ---------------------------------------------------------
.PHONY: test
test: tidy ## Run the Go test suite
	@echo "==> Running tests..."
	go test ./...

## ---------------------------------------------------------
## Build and Clean
## ---------------------------------------------------------
.PHONY: build
build: lint test ## Apply fixes, lint, test, and build bin/psrecord
	@echo "==> Building $(BINARY)..."
	@mkdir -p "$(BIN_DIR)"
	go build -o "$(BINARY)" ./cmd/psrecord

.PHONY: clean
clean: ## Clean build artifacts and test cache
	@echo "==> Cleaning build artifacts and test cache..."
	go clean -testcache
	rm -rf "$(BIN_DIR)"

.PHONY: help
help: ## Display this help message
	@awk 'BEGIN {FS = ":.*?## "} /^[a-zA-Z_-]+:.*?## / {printf "\033[36m%-14s\033[0m %s\n", $$1, $$2}' $(MAKEFILE_LIST)
