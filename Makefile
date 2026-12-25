.PHONY: all build test test-linux cover cover-html lint fmt tidy clean release-snapshot install-tools showroom help

GO              ?= go
GOLANGCI_LINT   ?= golangci-lint
COVERAGE_FILE   ?= coverage.out
COVERAGE_MIN    ?= 95
BINARY          ?= envocabulary
PKGS            ?= ./...

GOLANGCI_VERSION ?= v2.16.0
GORELEASER_VERSION ?= v2.20.7

all: lint cover build  ## Run lint, tests with the coverage gate, and build (default)

build:  ## Build the binary
	$(GO) build -o $(BINARY) ./cmd/envocabulary

test:  ## Run tests
	$(GO) test -race $(PKGS)

test-linux:  ## Run tests inside a Linux Docker container (requires Docker)
	docker run --rm -v "$$PWD":/src -w /src golang:1.26 \
		sh -c 'apt-get update -qq && apt-get install -y -qq zsh >/dev/null 2>&1 && CI=1 go test -race ./...'

cover:  ## Run tests with coverage
	@$(GO) test -race -covermode=atomic -coverprofile=$(COVERAGE_FILE) $(PKGS)
	@cov=$$($(GO) tool cover -func=$(COVERAGE_FILE) | awk '/total:/ {gsub(/%/,"",$$3); print $$3}'); \
		echo "Coverage: $$cov%"; \
		echo ""; \
		if awk -v c=$$cov -v m=$(COVERAGE_MIN) 'BEGIN { exit (c+0 < m+0) ? 1 : 0 }'; then \
			echo "✓ coverage $$cov% meets minimum $(COVERAGE_MIN)%"; \
		else \
			echo "✗ coverage $$cov% is below minimum $(COVERAGE_MIN)%"; \
			exit 1; \
		fi

cover-html: cover  ## Generate HTML coverage report
	@$(GO) tool cover -html=$(COVERAGE_FILE) -o coverage.html
	@echo "Open coverage.html in your browser to inspect line-by-line coverage."

lint:  ## Run golangci-lint
	$(GOLANGCI_LINT) run $(PKGS)

fmt:  ## Format code with the formatters from .golangci.yml
	$(GOLANGCI_LINT) fmt $(PKGS)

tidy:  ## Tidy go.mod
	$(GO) mod tidy

clean:  ## Remove build artifacts
	rm -f $(BINARY) $(COVERAGE_FILE) coverage.html
	rm -rf dist/

showroom: build  ## Run report on the built-in demo config (needs zsh); FLAGS=--html for the page
	@./$(BINARY) report --demo $(FLAGS)

release-snapshot:  ## Build a local snapshot release with goreleaser (requires goreleaser installed)
	goreleaser release --snapshot --clean --skip=sign

install-tools:  ## Install dev tooling pinned to the versions CI uses
	$(GO) install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_VERSION)
	$(GO) install github.com/goreleaser/goreleaser/v2@$(GORELEASER_VERSION)

help:  ## Show this help
	@grep -E '^[a-zA-Z_-]+:.*?## ' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "  %-18s %s\n", $$1, $$2}'
