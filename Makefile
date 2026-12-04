VERSION    ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
GIT_COMMIT ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo unknown)
BUILD_DATE ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)

LDFLAGS := -X github.com/agnieszka-app/aga/cmd.version=$(VERSION) \
	-X github.com/agnieszka-app/aga/cmd.gitCommit=$(GIT_COMMIT) \
	-X github.com/agnieszka-app/aga/cmd.buildDate=$(BUILD_DATE)

.PHONY: build install test

# builds ./aga in the repository
build:
	go build -ldflags "$(LDFLAGS)" -o aga .

# installs aga into $GOBIN, or $GOPATH/bin when GOBIN is unset
install:
	go install -ldflags "$(LDFLAGS)" .

# runs all tests, e2e included (they build their own binary)
test:
	go test ./...

# a Makefile.local next to this file adds targets of your own; make runs
# without it
-include Makefile.local
