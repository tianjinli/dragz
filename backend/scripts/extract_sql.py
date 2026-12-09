#!/usr/bin/env python3
"""Extract static backtick SQL string literals out of Go source into .sql files.

Mechanical, behavior-preserving:
- Each raw string literal that contains a SQL keyword is replaced by sqlQuery("Name").
- `const x = <literal>` becomes `var x = sqlQuery("Name")`.
- SQL text is copied verbatim into sql/<source>.sql under a `-- name: <Name>` marker.
- Literals adjacent to `+` (string concatenation) or containing `%` (fmt templates
  or LIKE wildcards) are reported but NOT touched; handle them by hand.
- Non-SQL raw literals (regexps, messages) are ignored.
"""

import json
import os
import re
import sys

SQL_KEYWORD = re.compile(
    r"\b(select|insert|update|delete|alter|create|drop|truncate|with)\s+\S|do\s*\$\$",
    re.IGNORECASE,
)
TABLE_RE = re.compile(
    r"\b(?:from|into|update|join|table|index|function|view|constraint)\s+"
    r"(?:if\s+not\s+exists\s+|if\s+exists\s+)?([a-zA-Z_][a-zA-Z0-9_.]*)",
    re.IGNORECASE,
)
FUNC_RE = re.compile(r"func\s+(?:\([^)]*\)\s+)?([A-Za-z_][A-Za-z0-9_]*)\s*\(")
KINDS = {
    "select": "Select", "insert": "Insert", "update": "Update",
    "delete": "Delete", "with": "With", "alter": "Alter",
    "create": "Create", "drop": "Drop", "truncate": "Truncate",
    "grant": "Grant", "do": "Exec",
}


def scan_raw_literals(src: str):
    """Return (start, end, content, line) for every backtick raw literal, skipping
    comments and interpreted strings."""
    i, n = 0, len(src)
    out = []
    while i < n:
        c = src[i]
        two = src[i:i+2]
        if two == "//":
            j = src.find("\n", i)
            i = n if j < 0 else j + 1
        elif two == "/*":
            j = src.find("*/", i + 2)
            i = n if j < 0 else j + 2
        elif c == '"':
            i += 1
            while i < n and src[i] != '"':
                i += 2 if src[i] == "\\" else 1
            i += 1
        elif c == "`":
            j = src.find("`", i + 1)
            if j < 0:
                break
            line = src.count("\n", 0, i) + 1
            out.append((i, j + 1, src[i+1:j], line))
            i = j + 1
        else:
            i += 1
    return out


def func_name_before(src: str, pos: int) -> str:
    last = None
    for m in FUNC_RE.finditer(src, 0, pos):
        last = m.group(1)
    return last or "Stmt"


def base_name(src: str, start: int, content: str) -> str | None:
    m = SQL_KEYWORD.search(content)
    if not m:
        return None
    kw = (m.group(1) or "do").lower()
    kind = KINDS.get(kw, "Stmt")
    tm = TABLE_RE.search(content)
    table = tm.group(1).split(".")[-1] if tm else ""
    table = "".join(p[:1].upper() + p[1:] for p in table.split("_") if p)
    fn = func_name_before(src, start)
    return fn + kind + table


def is_concat_adjacent(src: str, start: int, end: int) -> bool:
    """Literal is part of a `+` concatenation chain."""
    before = src[:start].rstrip()
    after = src[end:].lstrip()
    return before.endswith("+") or after.startswith("+")


def process(path: str, loader: str, out_dir: str, used: dict, report: dict):
    with open(path, "r", encoding="utf-8") as f:
        src = f.read()
    lits = scan_raw_literals(src)
    edits, blocks, skipped = [], [], []
    for start, end, content, line in lits:
        base = base_name(src, start, content)
        if base is None:
            continue
        if re.search(r"%[sdfvqwgxbec]", content):
            skipped.append({"file": path, "line": line, "name": base, "reason": "fmt-template"})
            continue
        if is_concat_adjacent(src, start, end):
            skipped.append({"file": path, "line": line, "name": base, "reason": "concatenated"})
            continue
        count = used.get(base, 0) + 1
        used[base] = count
        name = base if count == 1 else f"{base}{count}"
        edits.append((start, end, name, line))
        blocks.append((name, content))

    if not edits:
        return

    for start, end, name, _line in sorted(edits, reverse=True):
        repl = f'{loader}("{name}")'
        # const -> var when the literal is assigned to a const declared on the
        # same line (single-line const decl, e.g. `const fooSQL = `).
        line_start = src.rfind("\n", 0, start) + 1
        prefix = src[line_start:start]
        if re.search(r"\bconst\s+\w+\s*=\s*$", prefix.rstrip()):
            new_head = re.sub(
                r"\bconst(\s+\w+\s*)=\s*$", r"var\1= ", prefix.rstrip()
            ) + " "
            src = src[:line_start] + new_head + src[start:]
            shift = len(new_head) - (start - line_start)
            start += shift
            end += shift
        src = src[:start] + repl + src[end:]

    os.makedirs(out_dir, exist_ok=True)
    base = os.path.splitext(os.path.basename(path))[0]
    sql_path = os.path.join(out_dir, base + ".sql")
    # Append when the file already holds entries from a previous pass.
    mode = "a" if os.path.exists(sql_path) else "w"
    with open(sql_path, mode, encoding="utf-8", newline="\n") as f:
        for name, content in blocks:
            f.write(f"-- name: {name}\n{content.strip(chr(10))}\n\n")

    with open(path, "w", encoding="utf-8", newline="") as f:
        f.write(src)

    report["extracted"].extend(
        {"file": path, "line": l, "name": n} for _s, _e, n, l in sorted(edits, key=lambda e: e[3])
    )
    report["skipped"].extend(skipped)


def go_targets(root: str, dirs):
    targets = []
    for rel in dirs:
        for fn in sorted(os.listdir(os.path.join(root, rel))):
            if fn.endswith(".go") and not fn.endswith("_test.go"):
                targets.append((os.path.join(rel, fn), "sqlQuery", rel + "/sql"))
    return targets


def main():
    root = sys.argv[1]  # backend dir
    report = {"extracted": [], "skipped": []}
    used: dict = {}
    targets = go_targets(root, ["internal/store", "internal/jobs", "internal/jobs/runner"])
    for rel, loader, outdir in targets:
        process(os.path.join(root, rel), loader, os.path.join(root, outdir), used, report)
    with open(os.path.join(root, "scripts", "extract_sql_report.json"), "w", encoding="utf-8") as f:
        json.dump(report, f, indent=1)
    print(f"extracted={len(report['extracted'])} skipped={len(report['skipped'])}")


if __name__ == "__main__":
    main()
