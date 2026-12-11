import ast
import io
from pathlib import Path
import tokenize


IGNORED = {
    tokenize.COMMENT, tokenize.NL, tokenize.NEWLINE,
    tokenize.INDENT, tokenize.DEDENT, tokenize.ENDMARKER,
}
DOCSTRING_OWNERS = (ast.Module, ast.ClassDef, ast.FunctionDef, ast.AsyncFunctionDef)


def count_code_lines(source: str) -> int:
    """Count physical lines with code, excluding comments and docstrings."""
    source_lines = source.split("\n")
    docstrings = []
    for node in ast.walk(ast.parse(source)):
        if isinstance(node, DOCSTRING_OWNERS) and ast.get_docstring(node, clean=False) is not None:
            expr = node.body[0]
            docstrings.append(((expr.lineno, expr.col_offset), (expr.end_lineno, expr.end_col_offset)))
    spans = iter(sorted(docstrings))
    span = next(spans, None)

    lines = set()
    for token in tokenize.generate_tokens(io.StringIO(source).readline):
        if token.type in IGNORED or (token.type == tokenize.OP and token.string == ";"):
            continue
        line, col = token.start
        # AST uses UTF-8 byte offsets; tokenize uses character offsets.
        if span is not None:
            pos = (line, len(source_lines[line - 1][:col].encode("utf-8")))
            while span is not None and pos >= span[1]:
                span = next(spans, None)
            if span is not None and span[0] <= pos < span[1]:
                continue
        lines.update(line + offset for offset, text in enumerate(token.string.split("\n")) if text.strip())
    return len(lines)


def code_lines_by_package(package: Path) -> dict[Path, int]:
    """Group direct files at the root and all others by first subdirectory."""
    counts: dict[Path, int] = {}
    for path in package.rglob("*.py"):
        parts = path.relative_to(package).parts
        group = package / parts[0] if len(parts) > 1 else package
        with tokenize.open(path) as source:
            counts[group] = counts.get(group, 0) + count_code_lines(source.read())
    return counts


def main() -> None:
    root = Path(__file__).resolve().parents[1]
    counts = {}
    for package in (root / "giorlib/src/giorlib", root / "giortui/src/giortui",
                    *root.glob("gior-plugins/*/src/*")):
        if package.is_dir() and not package.name.endswith(".egg-info"):
            counts.update(code_lines_by_package(package))
    rows = sorted((str(path.relative_to(root)), count) for path, count in counts.items())
    width = max([len("Package"), *(len(name) for name, _ in rows)])
    print(f"{'Package':<{width}}  {'LOC':>6}")
    for name, count in rows:
        print(f"{name:<{width}}  {count:>6}")
    print(f"{'TOTAL':<{width}}  {sum(count for _, count in rows):>6}")


if __name__ == "__main__":
    main()
