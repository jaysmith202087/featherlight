# Featherlight build tasks. Run `make help` for the list.
#
# Two toolchains, pinned in toolchains.env (see docs/BUILDING.md):
#   GO        modern Go for Windows 10+, macOS 13+ and Linux
#   GO_LEGACY Go 1.20, the last release that runs on Windows 7/8.1 and
#             macOS 10.13-10.14; also used for macOS 10.15-12
# `sh scripts/setup-go.sh legacy` installs go$(GO_LEGACY_VERSION) on PATH.

include toolchains.env

GO        ?= go
GO_LEGACY ?= go$(GO_LEGACY_VERSION)

PKG      := github.com/jaysmith202087/featherlight
VERSION  ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT   ?= $(shell git rev-parse --short HEAD 2>/dev/null)
DATE     ?= $(shell date -u +%Y-%m-%d)
LDFLAGS  := -s -w \
	-X $(PKG)/internal/version.Version=$(VERSION) \
	-X $(PKG)/internal/version.Commit=$(COMMIT) \
	-X $(PKG)/internal/version.Date=$(DATE)

BIN  := bin
DIST := dist

# os/arch pairs built with the modern toolchain. Keep in step with
# internal/toolchain.Targets (a unit test checks).
MODERN_TARGETS := windows/386 windows/amd64 darwin/amd64 darwin/arm64 \
	linux/386 linux/amd64 linux/arm linux/arm64
# os/arch pairs built with Go 1.20 for old Windows and old macOS.
LEGACY_TARGETS := windows/386 windows/amd64 darwin/amd64 darwin/arm64

# Per-architecture settings for the widest hardware reach: 32-bit x86 without
# SSE2 (Pentium III, Athlon XP) and ARMv6 (Raspberry Pi Zero/1).
ARCH_ENV = case $$arch in (386) echo GO386=softfloat;; (arm) echo GOARM=6;; esac

export CGO_ENABLED := 0
# Never let a newer go command silently download a different toolchain.
export GOTOOLCHAIN := local

.PHONY: help build test test-legacy vet fmt fmt-check cross cross-legacy gate toolchains clean

help: ## Show this help
	@grep -E '^[a-zA-Z_-]+:.*?## ' $(MAKEFILE_LIST) | \
		awk 'BEGIN {FS = ":.*?## "}; {printf "  %-14s %s\n", $$1, $$2}'

build: ## Build bin/featherlight for this machine
	$(GO) build -trimpath -ldflags "$(LDFLAGS)" -o $(BIN)/featherlight ./cmd/featherlight

test: ## Run unit tests (modern Go)
	$(GO) test ./...

test-legacy: ## Run unit tests with Go 1.20
	$(GO_LEGACY) test ./...

vet: ## Run go vet
	$(GO) vet ./...

fmt: ## Format all Go files
	gofmt -w .

fmt-check: ## Fail if any Go file needs gofmt
	@out=$$(gofmt -l .); if [ -n "$$out" ]; then echo "needs gofmt:"; echo "$$out"; exit 1; fi

cross: ## Cross-compile every modern target into dist/
	@for t in $(MODERN_TARGETS); do \
		os=$${t%/*}; arch=$${t#*/}; ext=""; [ $$os = windows ] && ext=.exe; \
		out=$(DIST)/featherlight-$$os-$$arch$$ext; \
		echo "build $$out"; \
		env $$($(ARCH_ENV)) GOOS=$$os GOARCH=$$arch $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o $$out ./cmd/featherlight || exit 1; \
	done

cross-legacy: ## Cross-compile legacy targets (Go 1.20) into dist/
	@for t in $(LEGACY_TARGETS); do \
		os=$${t%/*}; arch=$${t#*/}; ext=""; [ $$os = windows ] && ext=.exe; \
		out=$(DIST)/featherlight-$$os-$$arch-legacy$$ext; \
		echo "build $$out"; \
		env $$($(ARCH_ENV)) GOOS=$$os GOARCH=$$arch $(GO_LEGACY) build -trimpath -ldflags "$(LDFLAGS)" -o $$out ./cmd/featherlight || exit 1; \
	done

toolchains: ## Install the pinned legacy and modern Go toolchains
	sh scripts/setup-go.sh legacy
	sh scripts/setup-go.sh modern

gate: ## Full quality gate: fmt, vet, tests on both toolchains, all cross-builds
	GO=$(GO) GO_LEGACY=$(GO_LEGACY) sh scripts/gate.sh

clean: ## Remove build output
	rm -rf $(BIN) $(DIST)
