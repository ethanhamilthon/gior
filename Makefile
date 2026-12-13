PREFIX ?= $(HOME)/.local
BIN_DIR ?= $(PREFIX)/bin
GIOR_HOME ?= $(HOME)/.gior
VERSION := $(shell cat VERSION)
ifeq ($(shell uname),Darwin)
export MACOSX_DEPLOYMENT_TARGET ?= $(shell sw_vers -productVersion | cut -d. -f1,2)
export PKG_CONFIG_PATH := $(shell brew --prefix lua@5.4)/lib/pkgconfig:$(PKG_CONFIG_PATH)
endif
.PHONY: build test lint install plugins-override plugins-update loc clean
build:
	@set -e; lib=$$(pkg-config --variable=libdir lua5.4); \
	for archive in "$$lib/liblua5.4.a" "$$lib/liblua.a"; do \
		if test -f "$$archive"; then \
			CGO_CFLAGS="$$(pkg-config --cflags lua5.4)"  \
			go build -tags staticlua -trimpath -ldflags "-s -w -X main.version=$(VERSION) -linkmode external -extldflags '$$archive -lm -ldl'" -o bin/gior ./giorclient; exit; \
		fi; \
	done; echo 'Lua 5.4 static library missing' >&2; exit 1
test:
	go test -race ./...
lint:
	go vet ./...
install: build
	@BIN_DIR="$(BIN_DIR)" sh scripts/install.sh
plugins-override plugins-update:
	@GIOR_HOME="$(GIOR_HOME)" sh scripts/$@.sh
.PHONY: package bench live
package: build
	sh scripts/package.sh bin/gior $(VERSION) $$(go env GOOS) $$(go env GOARCH)
bench:
	go test -run '^$$' -bench=. -benchmem ./giorlib
live:
	@test -f live.local.json || { echo "Create live.local.json first"; exit 1; }
	go test -tags live -v -count=1 -run '^TestLive$$' ./giorlib
loc:
	@printf '%-12s %7s %8s %7s %7s %7s\n' Directory 'Go Prod' 'Go Tests' Lua C/H Total; \
	for dir in giorlib giorclient plugins; do \
		lines() { find "$$dir" -type f \( "$$@" \) -exec cat {} + | awk 'END {print NR}'; }; \
		echo "$$dir" $$(lines -name '*.go' ! -name '*_test.go') $$(lines -name '*_test.go') \
			$$(lines -name '*.lua') $$(lines -name '*.c' -o -name '*.h'); \
	done | awk 'BEGIN { fmt="%-12s %7d %8d %7d %7d %7d\n" } \
		{ printf fmt,$$1,$$2,$$3,$$4,$$5,$$2+$$3+$$4+$$5; p+=$$2; t+=$$3; l+=$$4; c+=$$5 } \
		END { printf fmt,"total",p,t,l,c,p+t+l+c }'
clean:
	rm -f bin/gior
