# SPDX-License-Identifier: GPL-3.0-only

MODULE      := github.com/mminichino/nimbus
BIN_DIR     := bin
VERSION     ?= $(shell git describe --tags --exact-match 2>/dev/null || (test -f VERSION && echo "v$$(tr -d '[:space:]' < VERSION)") || git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT      ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo unknown)
DATE        ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
LDFLAGS     := -s -w \
	-X $(MODULE)/internal/version.Version=$(VERSION) \
	-X $(MODULE)/internal/version.Commit=$(COMMIT) \
	-X $(MODULE)/internal/version.Date=$(DATE) \
	-X $(MODULE)/internal/version.AgentVersion=$(VERSION)

GO          ?= go
GOBIN       := $(shell $(GO) env GOPATH)/bin
GOLANGCI    ?= $(shell command -v golangci-lint || echo $(GOBIN)/golangci-lint)

.PHONY: all build build-agent test test-race lint licenses e2e clean spdx-check

all: build

build: $(BIN_DIR)/nimbus build-agent

$(BIN_DIR)/nimbus:
	@mkdir -p $(BIN_DIR)
	$(GO) build -ldflags "$(LDFLAGS)" -o $(BIN_DIR)/nimbus ./cmd/nimbus

build-agent:
	@mkdir -p $(BIN_DIR)
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 $(GO) build -ldflags "$(LDFLAGS)" -o $(BIN_DIR)/nimbus-agent ./cmd/nimbus-agent

test:
	$(GO) test ./...

test-race:
	$(GO) test -race ./...

lint: spdx-check
	$(GOLANGCI) run ./...

spdx-check:
	@missing=$$(find . -name '*.go' -not -path './vendor/*' | while read f; do \
		grep -q 'SPDX-License-Identifier: GPL-3.0-only' "$$f" || echo "$$f"; \
	done); \
	if [ -n "$$missing" ]; then \
		echo "Missing SPDX header in:"; echo "$$missing"; exit 1; \
	fi

licenses:
	@command -v go-licenses >/dev/null || $(GO) install github.com/google/go-licenses@latest
	@bin=$$(command -v go-licenses || echo "$$(go env GOPATH)/bin/go-licenses"); \
	"$$bin" check ./... --allowed_licenses=GPL-3.0,GPL-3.0-only,GPL-3.0-or-later,LGPL-3.0,LGPL-3.0-or-later,LGPL-2.1,LGPL-2.1-or-later,Apache-2.0,MIT,BSD-2-Clause,BSD-3-Clause,ISC,MPL-2.0

e2e: build
	$(GO) test -tags e2e ./test/e2e/...

clean:
	rm -rf $(BIN_DIR)
