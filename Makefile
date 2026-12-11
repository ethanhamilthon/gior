.PHONY: help install install-copy uninstall dev loc test build

help:
	@printf "%s\n" \
	  "make install       Install a standalone production snapshot and bundled plugins" \
	  "make dev           Run workspace gior with local .gior state" \
	  "make uninstall     Remove the gior CLI (keep settings and plugins)" \
	  "make loc           Count Python lines of code" \
	  "make test          Run the workspace tests" \
	  "make build         Build all workspace distributions"

install:
	bash scripts/install.sh

install-copy: install

dev:
	bash scripts/dev.sh $(ARGS)

uninstall:
	bash scripts/install.sh --uninstall

loc:
	uv run --no-project python scripts/loc.py

test:
	uv run --all-packages python -m unittest discover -v

build:
	uv build --all-packages
