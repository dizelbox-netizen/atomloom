#!/usr/bin/env python3
"""Refresh or check the native AtomLoom catalog from the local Go CLI."""

import argparse
import difflib
import json
import os
from pathlib import Path
import subprocess
import sys


ROOT = Path(__file__).resolve().parent.parent
DOC = ROOT / "docs" / "catalog.md"
START = "<!-- BEGIN GENERATED NATIVE CATALOG -->"
END = "<!-- END GENERATED NATIVE CATALOG -->"


def native_catalog():
    env = dict(os.environ, GOWORK="off", GOPROXY="off", GOSUMDB="off", GOTOOLCHAIN="local")
    data = subprocess.run(
        [env.get("GO") or "go", "run", "./cmd/atomloom", "atoms"],
        cwd=ROOT,
        env=env,
        check=True,
        stdout=subprocess.PIPE,
    )
    atoms = json.loads(data.stdout)
    if not isinstance(atoms, list) or not atoms:
        raise ValueError("CLI atoms must return a nonempty JSON array")
    return atoms


def render(atoms):
    rows = {}
    for atom in atoms:
        key = f"{atom['name']}@{atom['version']}"
        if key in rows:
            raise ValueError(f"duplicate native operation {key}")
        raw = atom["inputs"]
        if not isinstance(raw, dict):
            raise ValueError(f"invalid input ports for {key}")
        ports = ", ".join(f"`{name}`: `{kind}`" for name, kind in sorted(raw.items()))
        rows[key] = f"| `{key}` | {ports or 'None'} | `{atom['output']}` | `{atom['effect']}` |"
    return "\n".join([
        "",
        f"**{len(rows)} native operations** registered by the CLI. "
        "This generated count excludes composed formulas, packs, and host-only connectors.",
        "",
        "| Operation@version | Required ports | Result | Effect |",
        "| --- | --- | --- | --- |",
        *(rows[key] for key in sorted(rows)),
        "",
    ])


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--check", action="store_true", help="fail if the checked-in catalog is stale")
    args = parser.parse_args()
    try:
        current = DOC.read_text(encoding="utf-8")
        if current.count(START) != 1 or current.count(END) != 1 or current.index(START) >= current.index(END):
            raise ValueError("catalog markers missing, duplicated or out of order")
        head = current[:current.index(START)]
        tail = current[current.index(END) + len(END):]
        generated = head + START + "\n" + render(native_catalog()) + END + tail
        if generated == current:
            return 0
        if args.check:
            sys.stderr.writelines(difflib.unified_diff(
                current.splitlines(keepends=True), generated.splitlines(keepends=True),
                fromfile="docs/catalog.md", tofile="generated catalog",
            ))
            return 1
        DOC.write_text(generated, encoding="utf-8")
        return 0
    except (OSError, ValueError, KeyError, TypeError, subprocess.CalledProcessError) as exc:
        print(f"catalog: {exc}", file=sys.stderr)
        return 1


if __name__ == "__main__":
    sys.exit(main())
