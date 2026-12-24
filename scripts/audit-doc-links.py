#!/usr/bin/env python3
"""Audit bounded local inline Markdown links; never fetch a URL.

Default scope is README.md plus docs/*.md recursively. Optional --file paths
select a narrower release gate. Anchors, reference-style links, HTML links,
and URLs are not validated. Report missing local paths and unsafe traversal.
"""
from __future__ import annotations

import argparse
import json
from pathlib import Path, PurePosixPath
import re
import stat
import sys
from urllib.parse import unquote, urlsplit

ROOT = Path(__file__).resolve().parent.parent
INLINE = re.compile(r"\]\(([^)]+)\)")
MAX_FILES = 512
MAX_FILE = 1 << 20
MAX_LINKS = 32768


def relative_source(name: str) -> Path:
    q = PurePosixPath(name)
    if (q.is_absolute() or q.as_posix() != name or
            any(part in {"", ".", ".."} for part in name.split("/")) or
            "\\" in name or not name.endswith(".md")):
        raise ValueError("invalid documentation path")
    p = ROOT
    for part in q.parts:
        p /= part
        if stat.S_ISLNK(p.lstat().st_mode):
            raise ValueError("symlink documentation path")
    if not p.is_file() or p.stat().st_size > MAX_FILE:
        raise ValueError("missing or oversized Markdown source")
    return p


def audit(files: list[Path]) -> dict:
    if len(files) > MAX_FILES:
        raise ValueError("document count limit")
    issues = []
    local = external = anchors = 0
    for f in sorted(files):
        raw = f.read_bytes()
        if len(raw) > MAX_FILE:
            raise ValueError("document size limit")
        fenced: str | None = None
        for no, line in enumerate(raw.decode("utf-8", errors="strict").splitlines(), 1):
            # Ignore fenced code examples; this is not a complete Markdown parser.
            m = re.match(r"^\s{0,3}(`{3,}|~{3,})", line)
            if m:
                marker = m.group(1)
                if fenced is None:
                    fenced = marker
                elif marker[0] == fenced[0] and len(marker) >= len(fenced):
                    fenced = None
                continue
            if fenced is not None:
                continue
            for match in INLINE.finditer(line):
                link = match.group(1).strip()
                if link.startswith("#"):
                    anchors += 1
                    continue
                try:
                    parsed = urlsplit(link)
                except ValueError:
                    issues.append({"file":f.relative_to(ROOT).as_posix(),"line":no,
                                   "target":link,"reason":"invalid_link"})
                    continue
                if parsed.scheme or link.startswith("//"):
                    external += 1
                    continue
                local += 1
                if local + external + anchors > MAX_LINKS:
                    raise ValueError("link count limit")
                target = unquote(parsed.path)
                if not target or target.startswith("/") or "\\" in target:
                    reason = "unsafe_or_invalid_local_target"
                else:
                    try:
                        p = (f.parent / target).resolve()
                        p.relative_to(ROOT)
                        reason = "" if p.exists() else "missing"
                    except (OSError, ValueError):
                        reason = "unsafe_or_invalid_local_target"
                if reason:
                    issues.append({"file":f.relative_to(ROOT).as_posix(),"line":no,
                                   "target":link,"reason":reason})
    return {"scope":"local inline Markdown paths only", "documents":len(files),
            "local_links":local,"external_or_scheme_skipped":external,
            "fragment_only_skipped":anchors,"issues":issues}


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--file", action="append", default=[],
                        help="relative Markdown source; repeat for a focused scope")
    parser.add_argument("--strict", action="store_true", help="exit 1 if any reported missing/unsafe link")
    args = parser.parse_args()
    try:
        names = args.file or ["README.md", *sorted(p.relative_to(ROOT).as_posix()
                                                  for p in (ROOT / "docs").rglob("*.md"))]
        if len(names) != len(set(names)):
            raise ValueError("duplicate documentation path")
        result = audit([relative_source(name) for name in names])
    except (OSError, ValueError, UnicodeError) as exc:
        print("Documentation audit refused: " + str(exc), file=sys.stderr)
        return 2
    print(json.dumps(result, ensure_ascii=False, indent=2))
    return int(args.strict and bool(result["issues"]))


if __name__ == "__main__":
    sys.exit(main())
