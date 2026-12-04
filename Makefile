.PHONY: loc dev install

PREFIX ?= $(HOME)/.local

# Build release binary and install it to $(PREFIX)/bin/tuse.
install:
	cargo install --path crates/cli --root $(PREFIX) --locked --force

LOC_LIMIT := 5000

# Pure Rust lines per crate and its top-level modules: no blank lines, no comments,
# no tests (skips *tests.rs files, tests/ and benches/ dirs, #[cfg(test)] items).
# Fails when core is over $(LOC_LIMIT).
loc:
	@find crates -name '*.rs' -not -name '*tests.rs' \
		-not -path '*/tests/*' -not -path '*/benches/*' | sort | \
	xargs awk -v limit=$(LOC_LIMIT) -v width="$$(stty size < /dev/tty 2>/dev/null | cut -d' ' -f2)" ' \
	function out(s) { w = width > 0 ? width : 120; \
		if (length(s) > w) s = substr(s, 1, w - 3) "..."; print s } \
	FNR == 1 { skip = 0; blk = 0; split(FILENAME, p, "/"); crate = p[2]; \
		mod = p[4]; sub(/\.rs$$/, "", mod); \
		root = length(p) == 4 || p[5] == "mod.rs"; \
		if (root && $$0 ~ /^\/\/!/) { d = $$0; sub(/^\/\/! ?/, "", d); desc[crate SUBSEP mod] = d; \
			if (mod == "lib" || mod == "main") desc[crate] = d } } \
	{ l = $$0; gsub(/^[ \t]+|[ \t]+$$/, "", l) } \
	blk { if (l ~ /\*\//) blk = 0; next } \
	l ~ /^\/\*/ { if (l !~ /\*\//) blk = 1; next } \
	skip == 1 { \
		if (l ~ /^#\[/ || l == "") next; \
		if (l ~ /\{/) { skip = 2; depth = 0 } else { skip = 0; next } } \
	skip == 2 { depth += gsub(/\{/, "{", l) - gsub(/\}/, "}", l); \
		if (depth <= 0) skip = 0; next } \
	l ~ /^#\[cfg\(test\)\]/ { skip = 1; next } \
	l == "" || l ~ /^\/\// { next } \
	{ n[crate]++; m[crate SUBSEP mod]++; total++ } \
	END { \
		nc = 0; for (c in n) cs[++nc] = c; \
		for (i = 1; i <= nc; i++) for (j = i + 1; j <= nc; j++) \
			if (n[cs[j]] > n[cs[i]]) { t = cs[i]; cs[i] = cs[j]; cs[j] = t } \
		for (i = 1; i <= nc; i++) { c = cs[i]; out(sprintf("%-14s %6d  %s", c, n[c], desc[c])); \
			k = 0; delete ms; \
			for (key in m) { split(key, q, SUBSEP); if (q[1] == c) ms[++k] = q[2] } \
			for (a = 1; a <= k; a++) for (b = a + 1; b <= k; b++) \
				if (m[c SUBSEP ms[b]] > m[c SUBSEP ms[a]]) { t = ms[a]; ms[a] = ms[b]; ms[b] = t } \
			if (k > 1) for (a = 1; a <= k; a++) out(sprintf("   %-11s %6d  %s", ms[a], m[c SUBSEP ms[a]], desc[c SUBSEP ms[a]])) } \
		printf "%-14s %6d\n", "total", total; \
		printf "%-14s %6d / %d\n", "core limit", n["core"], limit; \
		if (n["core"] > limit) { print "core is over the limit!"; exit 1 } }'
