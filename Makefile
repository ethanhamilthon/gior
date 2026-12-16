PREFIX ?= $(HOME)/.local
BIN_DIR ?= $(PREFIX)/bin
VERSION := $(shell cat VERSION)
LDFLAGS := -s -w -X main.version=$(VERSION)
ifeq ($(shell uname),Darwin)
export MACOSX_DEPLOYMENT_TARGET ?= $(shell sw_vers -productVersion | cut -d. -f1,2)
endif
.PHONY: build package test lint install loc clean
build:
	CGO_ENABLED=1 go build -trimpath -ldflags "$(LDFLAGS)" -o bin/gior ./giorclient
# Cross-build a release archive: GOOS=linux GOARCH=arm64 CC="zig cc -target aarch64-linux-gnu" make package
package:
	@set -e; name=gior-$(VERSION)-$$(go env GOOS)-$$(go env GOARCH); \
	rm -rf "dist/$$name" "dist/$$name.tar.gz" "dist/$$name.tar.gz.sha256"; mkdir -p "dist/$$name"; \
	ld="$(LDFLAGS)"; test "$$(go env GOOS)" = linux && ld="$$ld -extldflags=-s"; \
	CGO_ENABLED=1 go build -trimpath -ldflags "$$ld" -o "dist/$$name/gior" ./giorclient; \
	cp README.md LICENSE VERSION scripts/install.sh "dist/$$name/"; \
	cd dist; COPYFILE_DISABLE=1 tar -czf "$$name.tar.gz" "$$name"; \
	shasum -a 256 "$$name.tar.gz" > "$$name.tar.gz.sha256"; echo "dist/$$name.tar.gz"
test: live
lint:
	go vet ./...
install: build
	@BIN_DIR="$(BIN_DIR)" sh scripts/install.sh
.PHONY: live
live:
	go test -race -cover -tags live -v -count=1 ./giorlib
loc:
	@printf '%-12s %7s %8s %7s %7s %7s\n' Directory 'Go Prod' 'Go Tests' Lua C/H Total; \
	for dir in giorlib giorclient; do \
		lines() { find "$$dir" -type f ! -path '*/internal/lua/src/*' \( "$$@" \) -exec cat {} + | awk 'END {print NR}'; }; \
		echo "$$dir" $$(lines -name '*.go' ! -name '*_test.go') $$(lines -name '*_test.go') \
			$$(lines -name '*.lua') $$(lines -name '*.c' -o -name '*.h'); \
	done | awk 'BEGIN { fmt="%-12s %7d %8d %7d %7d %7d\n" } \
		{ printf fmt,$$1,$$2,$$3,$$4,$$5,$$2+$$3+$$4+$$5; p+=$$2; t+=$$3; l+=$$4; c+=$$5 } \
		END { printf fmt,"total",p,t,l,c,p+t+l+c }'
clean:
	rm -f bin/gior
