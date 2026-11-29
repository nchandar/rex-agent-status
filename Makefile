# Reproducible build, format, lint and test. Pinned tools install once into
# bin/tools (gitignored) so repeat runs skip `go run` rebuilds; the independent
# stages of check run in parallel and each prints one timed line.

GO ?= go
LOCAL_PREFIX := github.com/nchandar/rex-agent-status
JOBS ?= $(shell getconf _NPROCESSORS_ONLN 2>/dev/null || echo 4)

TOOLS_DIR := $(CURDIR)/bin/tools
GOFUMPT := $(TOOLS_DIR)/gofumpt
GOIMPORTS := $(TOOLS_DIR)/goimports
STATICCHECK := $(TOOLS_DIR)/staticcheck
GOVULNCHECK := $(TOOLS_DIR)/govulncheck
GORELEASER := $(TOOLS_DIR)/goreleaser

# Format only tracked Go files: a tree scan would also read worker worktrees under .devkit/ and build output.
GO_FILES := $(shell git ls-files '*.go')

GOFUMPT_VERSION := v0.12.0
GOIMPORTS_VERSION := v0.53.0
STATICCHECK_VERSION := v0.8.2
GOVULNCHECK_VERSION := v1.10.0
GORELEASER_VERSION := v2.20.3

# make 3.81 (macOS system make) has no --output-sync; make 4+ keeps each
# stage's output in one block.
SYNC := $(shell $(MAKE) --no-print-directory -f /dev/null --output-sync=none >/dev/null 2>&1 && echo --output-sync=target)

STAGE := ./scripts/stage.sh
LOG_DIR := bin/logs

.PHONY: fmt fmt-check vet staticcheck vulncheck lint test test-ci test-fast test-npm tidy-check \
	build tools tools-release release-check release-snapshot test-install \
	check check-fast check-stages check-fast-stages help FORCE

# Install the pinned tools once into bin/tools. Parallel stages all want them,
# so one installer at a time.
tools:
	@mkdir -p $(TOOLS_DIR)
	@lock=$(TOOLS_DIR)/.lock; tries=0; \
	while ! mkdir "$$lock" 2>/dev/null; do \
		tries=$$((tries + 1)); \
		if [ $$tries -gt 600 ]; then echo "tools: lock $$lock is stuck"; exit 1; fi; \
		sleep 0.1; \
	done; \
	trap 'rmdir "$$lock"' EXIT; \
	test -x $(GOFUMPT) || GOBIN=$(TOOLS_DIR) $(GO) install mvdan.cc/gofumpt@$(GOFUMPT_VERSION); \
	test -x $(GOIMPORTS) || GOBIN=$(TOOLS_DIR) $(GO) install golang.org/x/tools/cmd/goimports@$(GOIMPORTS_VERSION); \
	test -x $(STATICCHECK) || GOBIN=$(TOOLS_DIR) $(GO) install honnef.co/go/tools/cmd/staticcheck@$(STATICCHECK_VERSION); \
	test -x $(GOVULNCHECK) || GOBIN=$(TOOLS_DIR) $(GO) install golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION)

# GoReleaser is only needed for releases, so it stays out of the check path.
tools-release:
	@mkdir -p $(TOOLS_DIR)
	@test -x $(GORELEASER) || GOBIN=$(TOOLS_DIR) $(GO) install github.com/goreleaser/goreleaser/v2@$(GORELEASER_VERSION)

# Fail when .goreleaser.yaml is invalid. GoReleaser v2.20 marks brews as
# deprecated but still supports it; keep the formula because Homebrew casks do
# not run on Linux, and fail on everything except that one warning.
release-check: tools-release
	@out="$$($(GORELEASER) check 2>&1)"; code=$$?; \
	if [ $$code -eq 0 ]; then echo "release-check: ok"; exit 0; fi; \
	if [ $$code -eq 2 ] && printf '%s\n' "$$out" | grep -q 'uses deprecated properties'; then \
		echo "release-check: valid; brews is deprecated in GoReleaser v2.20, kept for the Linux formula"; exit 0; fi; \
	printf '%s\n' "$$out"; exit $$code

# Build the release artifacts into dist/ without publishing anything.
release-snapshot: tools-release
	$(GORELEASER) release --snapshot --clean --skip=publish

# Exercise install.sh against the snapshot artifacts.
test-install: release-snapshot
	./scripts/release/test-install.sh

# Format all Go files in place.
fmt: tools
	$(GOFUMPT) -w $(GO_FILES)
	$(GOIMPORTS) -w -local $(LOCAL_PREFIX) $(GO_FILES)

# Fail when gofumpt or goimports would rewrite a file.
fmt-check: tools
	@out="$$($(GOFUMPT) -l $(GO_FILES))"; \
	if [ -n "$$out" ]; then echo "gofumpt would reformat:"; echo "$$out"; echo "run: make fmt"; exit 1; fi
	@out="$$($(GOIMPORTS) -l -local $(LOCAL_PREFIX) $(GO_FILES))"; \
	if [ -n "$$out" ]; then echo "goimports would reformat:"; echo "$$out"; echo "run: make fmt"; exit 1; fi
	@echo "fmt-check: clean"

# Run go vet.
vet:
	$(GO) vet ./...

# Run staticcheck.
staticcheck: tools
	$(STATICCHECK) ./...

# Fail on known vulnerabilities in code the module calls. Needs the vuln DB.
vulncheck: tools
	$(GOVULNCHECK) ./...

# Run go vet and staticcheck.
lint: vet staticcheck

# Tests through the build cache: the inner-loop test run.
test:
	$(GO) test -race ./...

# The gate: race detector, no cache, shuffled order.
test-ci:
	$(GO) test -race -count=1 -shuffle=on ./...

# Tests without the race detector, still cached: check-fast only.
test-fast:
	$(GO) test ./...

# The npm launcher and package generator tests; they need node and never publish.
test-npm:
	node --test 'scripts/npm/test/*.test.js'

# Fail if go mod tidy would change go.mod or go.sum.
tidy-check:
	@git rev-parse --is-inside-work-tree >/dev/null 2>&1 || { echo "tidy-check needs a git worktree to diff go.mod and go.sum"; exit 1; }
	@$(GO) mod tidy
	@if [ -n "$$(git status --porcelain -- go.mod go.sum)" ]; then \
		echo "go mod tidy changed files:"; git status --porcelain -- go.mod go.sum; exit 1; fi
	@echo "tidy-check: clean"

# Build the binary to ./bin/agent-status.
build:
	@mkdir -p bin
	$(GO) build -o ./bin/agent-status ./cmd/agent-status

# The full gate: format, vet, staticcheck, tidy and race tests in parallel.
check: tools
	@rm -f $(LOG_DIR)/abort
	@start=$$(date +%s); \
	if $(MAKE) --no-print-directory -j$(JOBS) $(SYNC) check-stages; then \
		echo "check: ok in $$(($$(date +%s) - start))s"; \
	else \
		echo "check: FAILED in $$(($$(date +%s) - start))s"; exit 1; \
	fi

# Inner loop: the same gate without the race detector, tests served from cache.
check-fast: tools
	@rm -f $(LOG_DIR)/abort
	@start=$$(date +%s); \
	if $(MAKE) --no-print-directory -j$(JOBS) $(SYNC) check-fast-stages; then \
		echo "check-fast: ok in $$(($$(date +%s) - start))s"; \
	else \
		echo "check-fast: FAILED in $$(($$(date +%s) - start))s"; exit 1; \
	fi

check-stages: stage-fmt-check stage-lint stage-tidy-check stage-test-ci stage-test-npm
check-fast-stages: stage-fmt-check stage-lint stage-tidy-check stage-test-fast stage-test-npm

# One stage under scripts/stage.sh, which times it and can cancel the rest.
# FORCE: a pattern target is not phony, so this must always run.
stage-%: FORCE
	@STAGE_LOG_DIR=$(LOG_DIR) $(STAGE) $* $(MAKE) --no-print-directory $*

FORCE:

# Print the available targets.
help:
	@echo "targets:"
	@echo "  check        full gate in parallel: fmt-check, lint, tidy-check, test-ci"
	@echo "  check-fast   inner loop: fmt-check, lint, tidy-check, cached test-fast"
	@echo "  fmt          format Go files with gofumpt and goimports"
	@echo "  fmt-check    fail if formatting would change any file"
	@echo "  vet          run go vet"
	@echo "  staticcheck  run staticcheck"
	@echo "  vulncheck    fail on known vulnerabilities in called code"
	@echo "  lint         run go vet and staticcheck"
	@echo "  test         run tests with -race, cached"
	@echo "  test-ci      run tests with -race, no cache, shuffled"
	@echo "  test-npm     run the npm package generator and launcher tests"
	@echo "  tidy-check   fail if go mod tidy would change go.mod or go.sum"
	@echo "  build        build ./bin/agent-status"
	@echo "  tools        install the pinned tools into bin/tools"
	@echo "  tools-release install the pinned GoReleaser into bin/tools"
	@echo "  release-check check .goreleaser.yaml"
	@echo "  release-snapshot build release artifacts into dist/ without publishing"
	@echo "  test-install run scripts/release/test-install.sh on a fresh snapshot"
	@echo "  help         print this list"
