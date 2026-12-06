GO            ?= go
# Tools are installed by each developer, not pinned in go.mod (enumer is the
# exception: go.mod's tool directive, run by go generate as "go tool enumer").
# CI installs the same versions. make check-tools tells you what is missing;
# make install-tools installs the Go-installed ones (golangci-lint: see its
# install page).
GOLANGCI_LINT ?= golangci-lint
GOLANGCI_LINT_MOD     := github.com/golangci/golangci-lint/v2
# Keep in sync with the golangci-lint-action version in .github/workflows/ci.yml.
GOLANGCI_LINT_VERSION := v2.15.0
GOLANGCI_LINT_INSTALL := https://golangci-lint.run/docs/welcome/install/
# mockery v2: .mockery.yaml is a v2 configuration, which v3 does not read.
MOCKERY       ?= mockery
MOCKERY_MOD     := github.com/vektra/mockery/v2
MOCKERY_PKG     := $(MOCKERY_MOD)
MOCKERY_VERSION := v2.53.8
# install-tools installs these (TOOLS=mockery to pick).
TOOLS         ?= mockery
# git-cliff writes CHANGELOG.md from the git history (cliff.toml).
GIT_CLIFF     ?= git-cliff
GORELEASER    ?= goreleaser
PYTHON        ?= python3
MODULE        := $(shell awk '/^module / { print $$2; exit }' go.mod)
BIN           := structalign
COVERPROFILE  ?= coverage.out
# Coverage is measured on our code only: generated mocks are left out.
COVER_PKGS     = $(shell $(GO) list ./... | grep -v '^$(MODULE)/internal/mocks$$')
# screenshot: the ANSI capture docs/ansi2png.py renders into docs/diff.png.
SCREENSHOT_ANSI ?= /tmp/structalign-diff.ansi

.DEFAULT_GOAL := help
# Workflow targets (task, ci, generate) chain their steps as prerequisites,
# which make runs left to right. .NOTPARALLEL keeps that order under make -j:
# go already builds and tests in parallel on its own.
.NOTPARALLEL:
.PHONY: help task ci generate go-generate check-tools check-golangci-lint check-mockery install-tools build test cover lint lint-fix fmt fmt-check mod-check mocks tidy changelog changelog-unreleased install test-update smoke screenshot release snapshot release-check clean

help: ## Show available targets
	@grep -E '^[a-z-]+:.*## ' $(MAKEFILE_LIST) | awk 'BEGIN{FS=":.*## "}{printf "  %-20s %s\n",$$1,$$2}'

task: generate tidy lint-fix fmt ci ## Before a commit: generate, tidy, fix, format, then run ci (edits files)

ci: mod-check fmt-check lint cover smoke ## All checks, read-only: mod-check, fmt-check, lint, cover, smoke (same as CI)

generate: go-generate mocks ## go generate ./... + regenerate mocks

go-generate: ## go generate ./... (enumer, through go.mod's tool directive)
	$(GO) generate ./...

check-tools: check-golangci-lint check-mockery ## Check every tool: missing → error with how to install it; other version → warning

# Each target checks only the tools it runs.
check-golangci-lint:
	@bash scripts/check-tool.sh GOLANGCI_LINT $(GOLANGCI_LINT) $(GOLANGCI_LINT_MOD) $(GOLANGCI_LINT_VERSION) "$(GOLANGCI_LINT_INSTALL)"

check-mockery:
	@bash scripts/check-tool.sh MOCKERY $(MOCKERY) $(MOCKERY_MOD) $(MOCKERY_VERSION) "make install-tools TOOLS=mockery"

install-tools: ## go install the pinned mockery (TOOLS=mockery picks; needs network)
	$(if $(filter-out mockery,$(TOOLS)),$(error unknown TOOLS: $(filter-out mockery,$(TOOLS)); known: mockery))
	$(if $(filter mockery,$(TOOLS)),$(GO) install $(MOCKERY_PKG)@$(MOCKERY_VERSION))

build: ## Build the binary into ./structalign
	$(GO) build -o $(BIN) .

test: ## Run all tests with the race detector
	$(GO) test -race -count=1 ./...

cover: ## Run tests with a coverage summary (mocks excluded)
	$(GO) test -race -covermode=atomic -coverprofile=$(COVERPROFILE) $(COVER_PKGS)
	$(GO) tool cover -func=$(COVERPROFILE) | tail -1

lint: check-golangci-lint ## go vet + golangci-lint
	$(GO) vet ./...
	$(GOLANGCI_LINT) run ./...

lint-fix: check-golangci-lint ## go fix + golangci-lint --fix (edits files)
	$(GO) fix ./...
	$(GOLANGCI_LINT) run --fix ./...

fmt: check-golangci-lint ## Format the code (gofumpt + gci)
	$(GOLANGCI_LINT) fmt ./...

fmt-check: check-golangci-lint ## Fail if any file is not formatted
	$(GOLANGCI_LINT) fmt --diff ./...

mod-check: ## Fail if go.mod/go.sum need tidying (read-only, needs go 1.23+), then verify
	$(GO) mod tidy -diff
	$(GO) mod verify

# A mockery v3 binary would not fail on the v2 configuration in a useful way,
# and check-tool.sh only warns on another version: refuse another major here.
mocks: check-mockery ## Regenerate internal/mocks with mockery v2 (.mockery.yaml)
	@$(GO) version -m "$$(command -v $(MOCKERY))" | grep -q '[[:space:]]$(MOCKERY_MOD)[[:space:]]' || { \
		echo "error: $(MOCKERY) is not mockery v2 ($(MOCKERY_MOD)): make install-tools TOOLS=mockery" >&2; exit 1; }
	$(MOCKERY)

tidy: ## go mod tidy + verify
	$(GO) mod tidy && $(GO) mod verify

changelog: ## Regenerate CHANGELOG.md from the git history (git-cliff)
	$(GIT_CLIFF) -o CHANGELOG.md

changelog-unreleased: ## Preview the next release's changelog section (git-cliff)
	$(GIT_CLIFF) --unreleased

# Extras: targets only this repository has.

install: ## Install the binary into $GOBIN / $GOPATH/bin
	$(GO) install .

test-update: ## Regenerate the .golden fixtures
	$(GO) test ./... -update

smoke: ## Exercise both modes against the bundled sample (./_example)
	$(GO) run . -inspect ./_example
	@if $(GO) run . ./_example; then \
		echo "expected non-zero exit when reorderings are found"; exit 1; \
	fi

screenshot: build ## Regenerate docs/diff.png (needs python3 + pillow)
	./$(BIN) -color=always -type=Record ./_example > $(SCREENSHOT_ANSI) || true
	$(PYTHON) docs/ansi2png.py $(SCREENSHOT_ANSI) docs/diff.png "$$ structalign -type=Record ./_example"

release: ## Write CHANGELOG.md for a release: make release TAG=v0.3.0
	@test -n '$(TAG)' || { echo 'usage: make release TAG=vX.Y.Z'; exit 1; }
	$(GIT_CLIFF) --tag $(TAG) -o CHANGELOG.md

snapshot: ## Build a local snapshot release with GoReleaser (no publish)
	$(GORELEASER) release --snapshot --clean

release-check: ## Validate .goreleaser.yaml
	$(GORELEASER) check

print-%: # make print-COVERPROFILE: print a variable
	@echo '$($*)'

clean: ## Remove build and coverage artefacts
	rm -rf $(BIN) dist/ coverage.* *.out
