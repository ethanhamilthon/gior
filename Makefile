PREFIX ?= $(HOME)/.local
BIN_DIR ?= $(PREFIX)/bin
GIOR_HOME ?= $(HOME)/.gior
ifeq ($(shell uname),Darwin)
export MACOSX_DEPLOYMENT_TARGET ?= $(shell sw_vers -productVersion | cut -d. -f1,2)
export PKG_CONFIG_PATH := $(shell brew --prefix lua@5.4)/lib/pkgconfig:$(PKG_CONFIG_PATH)
endif
.PHONY: build test lint install loc clean
build:
	@set -e; lib=$$(pkg-config --variable=libdir lua5.4); \
	for archive in "$$lib/liblua5.4.a" "$$lib/liblua.a"; do \
		if test -f "$$archive"; then \
			CGO_CFLAGS="$$(pkg-config --cflags lua5.4)"  \
			go build -tags staticlua -trimpath -ldflags "-s -w -linkmode external -extldflags '$$archive -lm -ldl'" -o bin/gior ./giorclient; exit; \
		fi; \
	done; echo 'Lua 5.4 static library missing' >&2; exit 1
test:
	go test -race ./...
lint:
	go vet ./...
install: build
	@BIN_DIR="$(BIN_DIR)" GIOR_HOME="$(GIOR_HOME)" sh scripts/install.sh
.PHONY: package bench live
package: build
	sh scripts/package.sh bin/gior $$(go env GOOS) $$(go env GOARCH)
bench:
	go test -run '^$$' -bench=. -benchmem ./giorlib
live:
	@test -f live.local.json || { echo "Create live.local.json first"; exit 1; }
	go test -tags live -v -count=1 -run '^TestLive$$' ./giorlib
loc:
	@total=0; for dir in giorlib giorclient; do \
		lines=$$(find "$$dir" -type f -name '*.go' -exec cat {} + | awk 'END {print NR}'); \
		echo "$$dir: $$lines lines"; \
		total=$$((total + lines)); \
	done; echo "total: $$total lines"
clean:
	rm -f bin/gior
