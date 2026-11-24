PRODUCT_ID ?= paracetamol
DISPLAY_NAME ?= Paracetamol
STATE_NAMESPACE ?= $(PRODUCT_ID)
IMAGE_NAMESPACE ?= localhost/$(PRODUCT_ID)
LABEL_NAMESPACE ?= io.github.fff7d1bc.$(PRODUCT_ID)
# Empty means the Go identity package derives the normalized prefix from the
# command name. A build may still select an explicit spelling when needed.
ENV_PREFIX ?=
GO_PACKAGE := .
BUILD_ROOT := $(CURDIR)/build
GOTOOLCHAIN ?= local
# GOTELEMETRY and GOTELEMETRYDIR are read-only go env queries, not overrides.
# Scope the supported config-directory override to Go, never the launcher or
# executed tests. Fresh checkout-local telemetry keeps Go's default local mode.
GO_CONFIG_ENV := env XDG_CONFIG_HOME="$(BUILD_ROOT)/go-config"
GO_COMMAND := $(GO_CONFIG_ENV) go
# Platform discovery uses the installed toolchain, with module selection off.
# A clean-only invocation must neither execute Go nor create state (including
# through a refused build symlink).
ifneq ($(filter-out clean,$(or $(MAKECMDGOALS),all)),)
HOST_GO_ENV := GOENV=off GO111MODULE=off GOTOOLCHAIN=local
HOST_GOOS := $(shell $(HOST_GO_ENV) $(GO_COMMAND) env GOOS)
HOST_GOARCH := $(shell $(HOST_GO_ENV) $(GO_COMMAND) env GOARCH)
endif
GOOS ?= $(HOST_GOOS)
GOARCH ?= $(HOST_GOARCH)
PLATFORM := $(GOOS)-$(GOARCH)
PLATFORM_BUILD_DIR := $(BUILD_ROOT)/$(PLATFORM)
# Make splits whitespace in target/prerequisite lists even inside quotes. Keep
# its graph checkout-relative; only Go's environment and the launcher result
# need absolute paths, so a checkout with spaces needs no Make-path escaping.
TARGET_BUILD_DIR := build/$(PLATFORM)
BIN_DIR := $(TARGET_BUILD_DIR)/bin
BIN := $(BIN_DIR)/$(PRODUCT_ID)
STATIC_BIN := $(BIN_DIR)/$(PRODUCT_ID)-static
GUFO_RECHECK_BIN := $(BIN_DIR)/gufo-recheck
GUFO_RECHECK_ASSETS := tools/gufo-recheck tools/gufo-recheck/testdata tools/gufo-recheck/Containerfile.fragment $(wildcard tools/gufo-recheck/testdata/*.json)
LLAMA_ACCEPTANCE_BIN := $(BIN_DIR)/llama-acceptance
LLAMA_ACCEPTANCE_ASSETS := $(shell find tools/llama-acceptance ! -name '*.go' -print)
ENGINE_SMOKE_BIN := $(BIN_DIR)/engine-smoke
ENGINE_SMOKE_ASSETS := $(shell find tools/engine-smoke ! -name '*.go' -print)
# Keep host packages explicit: frozen evaluation modules and ignored local
# content are repository inputs, not control-plane packages.
GO_SOURCE_ROOTS := main.go internal tools $(wildcard cmd)
GO_SOURCES := $(shell find $(GO_SOURCE_ROOTS) -type f -name '*.go' -print)
GO_SOURCE_DIRS := . $(shell find $(GO_SOURCE_ROOTS) -type d -print)
GO_PACKAGES := . ./internal/... ./tools/... $(if $(wildcard cmd),./cmd/...)
GO_MODULE_FILES := go.mod $(wildcard go.sum)
WEB_ASSETS := $(shell find internal/gateway/assets -print)
# Existing-file lists alone forget removed inputs. Directory mtimes also track
# deletion (including a whole subtree through its parent) without invoking the
# compiler or replacing an unchanged binary on every launcher call. As with file
# mtimes, timestamp-preserving checkout transfers still require make -B build.
GO_BUILD_INPUTS := Makefile tools/go-test-exec.sh $(GO_MODULE_FILES) $(GO_SOURCES) $(GO_SOURCE_DIRS) $(WEB_ASSETS)
GOCACHE := $(PLATFORM_BUILD_DIR)/gocache
GOMODCACHE := $(PLATFORM_BUILD_DIR)/gomodcache
GOPATH := $(PLATFORM_BUILD_DIR)/gopath
GOTMPDIR := $(PLATFORM_BUILD_DIR)/tmp
TMP_TARGET_DIR := $(TARGET_BUILD_DIR)/tmp
GOENV := off
GOFLAGS := -modcacherw -buildvcs=false
IDENTITY_LDFLAGS := -X 'paracetamol/internal/identity.CommandName=$(PRODUCT_ID)' \
	-X 'paracetamol/internal/identity.DisplayName=$(DISPLAY_NAME)' \
	-X 'paracetamol/internal/identity.StateNamespace=$(STATE_NAMESPACE)' \
	-X 'paracetamol/internal/identity.EnvPrefix=$(ENV_PREFIX)' \
	-X 'paracetamol/internal/identity.ImageNamespace=$(IMAGE_NAMESPACE)' \
	-X 'paracetamol/internal/identity.LabelNamespace=$(LABEL_NAMESPACE)'

export GOOS
export GOARCH
export GOCACHE
export GOMODCACHE
export GOPATH
export GOTMPDIR
export GOENV
export GOFLAGS
export GOTOOLCHAIN

.PHONY: all build static gufo-recheck llama-acceptance engine-smoke test race check clean print-bin launcher-binary

all: build

build: $(BIN)

static: $(STATIC_BIN)

# Developer-only research tool. Never part of all, build, or managed images.
gufo-recheck: $(GUFO_RECHECK_BIN)

# Explicit maintainer helper. Building it never starts an acceptance request.
llama-acceptance: $(LLAMA_ACCEPTANCE_BIN)

# Manual pre-acceptance screen. It is not part of all, build, or managed images.
engine-smoke: $(ENGINE_SMOKE_BIN)

$(LLAMA_ACCEPTANCE_BIN): $(GO_BUILD_INPUTS) $(LLAMA_ACCEPTANCE_ASSETS) | $(BIN_DIR) $(TMP_TARGET_DIR)
	@set -eu; \
	temporary="$$(mktemp "$(BIN_DIR)/.llama-acceptance.XXXXXX")"; \
	trap 'rm -f "$$temporary"' EXIT; \
	trap 'exit 130' INT; trap 'exit 143' TERM; trap 'exit 129' HUP; \
	$(GO_COMMAND) build -trimpath -ldflags "$(IDENTITY_LDFLAGS)" -o "$$temporary" ./tools/llama-acceptance; \
	test -s "$$temporary"; \
	chmod 0755 "$$temporary"; \
	mv -f "$$temporary" "$(LLAMA_ACCEPTANCE_BIN)"; \
	trap - EXIT INT TERM HUP

$(ENGINE_SMOKE_BIN): $(GO_BUILD_INPUTS) $(ENGINE_SMOKE_ASSETS) | $(BIN_DIR) $(TMP_TARGET_DIR)
	@set -eu; \
	temporary="$$(mktemp "$(BIN_DIR)/.engine-smoke.XXXXXX")"; \
	trap 'rm -f "$$temporary"' EXIT; \
	trap 'exit 130' INT; trap 'exit 143' TERM; trap 'exit 129' HUP; \
	$(GO_COMMAND) build -trimpath -ldflags "$(IDENTITY_LDFLAGS)" -o "$$temporary" ./tools/engine-smoke; \
	test -s "$$temporary"; \
	chmod 0755 "$$temporary"; \
	mv -f "$$temporary" "$(ENGINE_SMOKE_BIN)"; \
	trap - EXIT INT TERM HUP

# Restoring XDG at execution differs from the Go driver's environment; do not
# reuse test results hashed against the driver's isolated config path.
test: | $(TMP_TARGET_DIR)
	PARACETAMOL_TEST_XDG_CONFIG_HOME_SET="$${XDG_CONFIG_HOME+x}" \
	PARACETAMOL_TEST_XDG_CONFIG_HOME="$${XDG_CONFIG_HOME-}" \
	$(GO_COMMAND) test -count=1 -exec 'sh "$(CURDIR)/tools/go-test-exec.sh"' $(GO_PACKAGES)
	PYTHONDONTWRITEBYTECODE=1 python3 -m unittest discover -s tests

race:
	@test "$(HOST_GOOS)" = linux && test "$(PLATFORM)" = "$(HOST_GOOS)-$(HOST_GOARCH)" || { \
		printf '%s\n' 'make race supports only the native Linux target'; \
		exit 2; \
	}
	mkdir -p "$(GOCACHE)" "$(GOMODCACHE)" "$(GOPATH)" \
		"$(GOTMPDIR)"
	PARACETAMOL_TEST_XDG_CONFIG_HOME_SET="$${XDG_CONFIG_HOME+x}" \
	PARACETAMOL_TEST_XDG_CONFIG_HOME="$${XDG_CONFIG_HOME-}" \
	CGO_ENABLED=1 $(GO_COMMAND) test -race -count=1 -exec 'sh "$(CURDIR)/tools/go-test-exec.sh"' $(GO_PACKAGES)

check: | $(TMP_TARGET_DIR)
	@test -z "$$($(GO_CONFIG_ENV) gofmt -l $(GO_SOURCES))" || { \
		printf '%s\n' 'Go source needs formatting:'; \
		$(GO_CONFIG_ENV) gofmt -l $(GO_SOURCES); \
		exit 1; \
	}
	$(GO_COMMAND) vet $(GO_PACKAGES)

print-bin:
	@printf '%s\n' "$(CURDIR)/$(BIN)"

launcher-binary: build
	@printf '%s\n' "$(CURDIR)/$(BIN)"

$(BIN): $(GO_BUILD_INPUTS) | $(BIN_DIR) $(TMP_TARGET_DIR)
	@test "$$($(GO_COMMAND) env CGO_ENABLED)" = 1 || { \
		printf '%s\n' 'normal builds require CGO; use make static for the pure-Go binary'; \
		exit 2; \
	}
	@set -eu; \
	temporary="$$(mktemp "$(BIN_DIR)/.$(PRODUCT_ID).XXXXXX")"; \
	trap 'rm -f "$$temporary"' EXIT; \
	trap 'exit 130' INT; trap 'exit 143' TERM; trap 'exit 129' HUP; \
	$(GO_COMMAND) build -trimpath -ldflags "$(IDENTITY_LDFLAGS)" -o "$$temporary" "$(GO_PACKAGE)"; \
	test -s "$$temporary"; \
	chmod 0755 "$$temporary"; \
	mv -f "$$temporary" "$(BIN)"; \
	trap - EXIT INT TERM HUP

$(STATIC_BIN): $(GO_BUILD_INPUTS) | $(BIN_DIR) $(TMP_TARGET_DIR)
	@set -eu; \
	temporary="$$(mktemp "$(BIN_DIR)/.$(PRODUCT_ID)-static.XXXXXX")"; \
	trap 'rm -f "$$temporary"' EXIT; \
	trap 'exit 130' INT; trap 'exit 143' TERM; trap 'exit 129' HUP; \
	CGO_ENABLED=0 $(GO_COMMAND) build -trimpath -tags 'netgo osusergo' \
		-ldflags "-s -w -buildid= $(IDENTITY_LDFLAGS)" \
		-o "$$temporary" "$(GO_PACKAGE)"; \
	test -s "$$temporary"; \
	chmod 0755 "$$temporary"; \
	mv -f "$$temporary" "$(STATIC_BIN)"; \
	trap - EXIT INT TERM HUP
	@printf '%s\n' "static binary: $(CURDIR)/$(STATIC_BIN)"

$(GUFO_RECHECK_BIN): $(GO_BUILD_INPUTS) $(GUFO_RECHECK_ASSETS) | $(BIN_DIR) $(TMP_TARGET_DIR)
	@test "$$($(GO_COMMAND) env CGO_ENABLED)" = 1 || { \
		printf '%s\n' 'normal developer-tool builds require CGO'; \
		exit 2; \
	}
	@set -eu; \
	temporary="$$(mktemp "$(BIN_DIR)/.gufo-recheck.XXXXXX")"; \
	trap 'rm -f "$$temporary"' EXIT; \
	trap 'exit 130' INT; trap 'exit 143' TERM; trap 'exit 129' HUP; \
	$(GO_COMMAND) build -trimpath -ldflags "$(IDENTITY_LDFLAGS)" \
		-o "$$temporary" ./tools/gufo-recheck; \
	test -s "$$temporary"; \
	chmod 0755 "$$temporary"; \
	mv -f "$$temporary" "$(GUFO_RECHECK_BIN)"; \
	trap - EXIT INT TERM HUP
	@printf '%s\n' "developer tool: $(CURDIR)/$(GUFO_RECHECK_BIN)"

$(BIN_DIR) $(TMP_TARGET_DIR):
	mkdir -p "$(BIN_DIR)" "$(GOCACHE)" "$(GOMODCACHE)" \
		"$(GOPATH)" "$(GOTMPDIR)"

# Keep validation and mutation in one shell, even under make --ignore-errors.
# Recursive chmod follows a command-line symlink but is needed for Go caches.
clean:
	@set -eu; \
	test "$(BUILD_ROOT)" = "$(CURDIR)/build"; \
	if test -L "$(BUILD_ROOT)"; then \
		printf '%s\n' 'make clean refuses a symlink build directory' >&2; \
		exit 2; \
	fi; \
	if test -e "$(BUILD_ROOT)"; then \
		test -d "$(BUILD_ROOT)" || { \
			printf '%s\n' 'make clean requires a build directory' >&2; \
			exit 2; \
		}; \
		chmod -R u+w -- "$(BUILD_ROOT)"; \
		rm -rf -- "$(BUILD_ROOT)"; \
	fi
