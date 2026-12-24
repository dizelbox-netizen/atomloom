#!/usr/bin/env python3
"""Discover and independently check the synthetic AtomLoom Lab cookbook.

List is metadata-only. Inspect checks existing local artifacts and native
contracts, but does not execute formulas. Run is an explicit, pin-bound
pure-workspace execution and exact comparison with checked-in expected files.
No external service, write, shell, package discovery or Go build is used.
"""
from __future__ import annotations

import argparse
import hashlib
import json
import os
from pathlib import Path, PurePosixPath
import re
import stat
import subprocess
import sys
from typing import Any

ROOT = Path(__file__).resolve().parent.parent
INDEX = "examples/lab-cookbook-index.json"
MAX_FILE = 2 << 20
MAX_CLI = 512 << 20
MAX_OUTPUT = 4 << 20
PIN = re.compile(r"[0-9a-f]{64}")
NAME = re.compile(r"[a-z0-9][a-z0-9-]{0,100}")


class CheckError(Exception):
    pass


def need(ok: bool, message: str) -> None:
    if not ok:
        raise CheckError(message)


def digest(raw: bytes) -> str:
    return hashlib.sha256(raw).hexdigest()


def strict_json(raw: bytes) -> Any:
    def pairs(items: list[tuple[str, Any]]) -> dict[str, Any]:
        out: dict[str, Any] = {}
        for key, value in items:
            need(key not in out, "duplicate JSON member")
            out[key] = value
        return out

    def constant(_: str) -> None:
        raise CheckError("nonfinite JSON number")

    try:
        return json.loads(raw.decode("utf-8", errors="strict"),
                          object_pairs_hook=pairs, parse_constant=constant)
    except (ValueError, UnicodeError, RecursionError):
        raise CheckError("invalid bounded JSON") from None


def canonical(obj: Any) -> bytes:
    """Compare decoded types as well as values; bool does not equal int."""
    try:
        return json.dumps(obj, ensure_ascii=False, sort_keys=True,
                          separators=(",", ":"), allow_nan=False).encode("utf-8")
    except (ValueError, TypeError, UnicodeError, RecursionError):
        raise CheckError("invalid JSON output value") from None


def safe_relative(name: str) -> Path:
    need(isinstance(name, str) and len(name) <= 256 and "\\" not in name
         and all(ord(char) >= 32 for char in name), "invalid relative path")
    q = PurePosixPath(name)
    need(not q.is_absolute() and q.as_posix() == name and
         all(part not in {"", ".", ".."} for part in name.split("/")), "invalid relative path")
    p = ROOT
    try:
        for part in q.parts:
            p = p / part
            need(not stat.S_ISLNK(p.lstat().st_mode), "symlink path refused")
        need(p.is_file() and stat.S_ISREG(p.stat().st_mode), "not a regular file")
    except OSError:
        raise CheckError("local artifact unavailable") from None
    return p


def read_local(path: Path, limit: int = MAX_FILE) -> bytes:
    try:
        need(path.stat().st_size <= limit, "artifact size limit")
        with path.open("rb") as f:
            raw = f.read(limit + 1)
    except OSError:
        raise CheckError("local artifact unreadable") from None
    need(len(raw) <= limit, "artifact size limit")
    return raw


def valid_pin(value: Any) -> bool:
    return isinstance(value, str) and PIN.fullmatch(value) is not None


def valid_name(value: Any) -> bool:
    return isinstance(value, str) and NAME.fullmatch(value) is not None


def check_ref(reference: Any, prefix: str) -> tuple[Path, bytes]:
    need(isinstance(reference, dict) and set(reference) == {"path", "sha256"}
         and valid_pin(reference.get("sha256"))
         and isinstance(reference.get("path"), str)
         and reference["path"].startswith(prefix), "invalid artifact reference")
    path = safe_relative(reference["path"])
    raw = read_local(path)
    need(digest(raw) == reference["sha256"], "artifact SHA-256 mismatch")
    return path, raw


def index_schema(index: Any) -> list[dict[str, Any]]:
    need(isinstance(index, dict) and set(index) == {"format", "version", "fixture_kind", "labs"}
         and index["format"] == "atomloom.lab-cookbook" and type(index["version"]) is int
         and index["version"] == 1 and index["fixture_kind"] == "synthetic"
         and isinstance(index["labs"], list) and 1 <= len(index["labs"]) <= 128,
         "invalid cookbook index")
    ids: set[str] = set()
    count = 0
    for lab in index["labs"]:
        need(isinstance(lab, dict) and set(lab) == {"id", "title", "source", "portable", "plan_sha256", "variants"}
             and valid_name(lab["id"]) and lab["id"] not in ids
             and isinstance(lab["title"], str) and 1 <= len(lab["title"]) <= 160
             and valid_pin(lab["plan_sha256"]) and isinstance(lab["variants"], list)
             and 1 <= len(lab["variants"]) <= 32, "invalid lab descriptor")
        ids.add(lab["id"])
        prefix = "examples/" + lab["id"] + "/"
        expected_paths = set()
        for field in ("source", "portable"):
            ref = lab[field]
            need(isinstance(ref, dict) and set(ref) == {"path", "sha256"}
                 and valid_pin(ref.get("sha256")) and isinstance(ref.get("path"), str)
                 and ref["path"].startswith(prefix) and ref["path"] not in expected_paths,
                 "invalid lab artifact reference")
            expected_paths.add(ref["path"])
        vids: set[str] = set()
        for variant in lab["variants"]:
            need(isinstance(variant, dict) and set(variant) == {"id", "workspace", "expected"}
                 and valid_name(variant["id"]) and variant["id"] not in vids,
                 "invalid variant descriptor")
            vids.add(variant["id"])
            for field in ("workspace", "expected"):
                ref = variant[field]
                need(isinstance(ref, dict) and set(ref) == {"path", "sha256"}
                     and valid_pin(ref.get("sha256")) and isinstance(ref.get("path"), str)
                     and ref["path"].startswith(prefix) and ref["path"] not in expected_paths,
                     "invalid variant artifact reference")
                expected_paths.add(ref["path"])
            count += 1
    need(count <= 2048, "variant count limit")
    return index["labs"]


def checked_cli(path: Path, pin: str) -> Path:
    need(valid_pin(pin) and path.is_absolute() and not path.is_symlink(),
         "absolute native executable and SHA-256 required")
    try:
        need(stat.S_ISREG(path.stat().st_mode) and os.access(path, os.X_OK)
             and path.stat().st_size <= MAX_CLI, "invalid native executable")
        with path.open("rb") as file:
            h = hashlib.sha256()
            for chunk in iter(lambda: file.read(1 << 20), b""):
                h.update(chunk)
    except OSError:
        raise CheckError("native executable unavailable") from None
    need(h.hexdigest() == pin, "native executable SHA-256 mismatch")
    return path


def native(cli: Path, command: str, *args: object) -> Any:
    # The caller verified a trusted local executable digest. No shell and no
    # external capability; only these stock pure-workspace/contract commands.
    need(command in {"contract", "check-workspace", "run-workspace"}, "unexpected command")
    try:
        p = subprocess.run([str(cli), command, *map(str, args)], cwd=ROOT,
                           capture_output=True, stdin=subprocess.DEVNULL, timeout=45)
    except (OSError, subprocess.TimeoutExpired):
        raise CheckError("local native command failed: " + command) from None
    need(p.returncode == 0 and not p.stderr and len(p.stdout) <= MAX_OUTPUT,
         "local native command refused/failed: " + command)
    return strict_json(p.stdout)


def inspect_or_run(cli: Path, lab: dict[str, Any], variants: list[dict[str, Any]],
                   run: bool) -> list[dict[str, Any]]:
    prefix = "examples/" + lab["id"] + "/"
    source_path, source = check_ref(lab["source"], prefix)
    portable, portable_raw = check_ref(lab["portable"], prefix)
    need(isinstance(strict_json(portable_raw), dict), "invalid portable document")
    plan = lab["plan_sha256"]
    contract = native(cli, "contract", portable)
    need(isinstance(contract, dict) and contract.get("plan_hash") == plan,
         "portable plan SHA-256 mismatch")
    # Verify all selected workspace inputs, exact source and expected files
    # first. A changed fixture never gets a run just because its plan matches.
    prepared = []
    for var in variants:
        wsp, raw = check_ref(var["workspace"], prefix)
        _, expected = check_ref(var["expected"], prefix)
        doc = strict_json(raw)
        need(isinstance(doc, dict) and set(doc) == {"format", "version", "formula", "inputs"}
             and doc["format"] == "atomloom.studio.workspace" and type(doc["version"]) is int
             and doc["version"] == 1 and isinstance(doc["formula"], str)
             and isinstance(doc["inputs"], str), "invalid workspace document")
        need(doc["formula"].encode("utf-8") == source, "workspace/source bytes differ")
        need(isinstance(strict_json(doc["inputs"].encode("utf-8")), dict),
             "workspace inputs must be object")
        expect = strict_json(expected)
        need(isinstance(expect, dict), "expected outputs must be object")
        checked = native(cli, "check-workspace", wsp, "--expect-workspace", var["workspace"]["sha256"])
        need(isinstance(checked, dict) and checked.get("plan_hash") == plan,
             "workspace plan SHA-256 mismatch")
        prepared.append((var, wsp, expect, checked))
    result = []
    for var, wsp, expect, checked in prepared:
        if run:
            outputs = native(cli, "run-workspace", wsp, "--expect-plan", plan,
                             "--expect-workspace", var["workspace"]["sha256"])
            need(canonical(outputs) == canonical(expect), "fixture output mismatch")
        result.append({"lab": lab["id"], "variant": var["id"], "plan_sha256": plan,
                       "workspace_sha256": var["workspace"]["sha256"],
                       "expected_sha256": var["expected"]["sha256"],
                       "input_schema": checked.get("input_schema"), "output_schema": checked.get("output_schema"),
                       "state": "exact_fixture_match" if run else "checked_contract_no_run"})
    return result


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("mode", choices=("list", "inspect", "run"),
                        help="list only metadata; inspect only contracts; run explicitly executes pure synthetic presets")
    parser.add_argument("--lab", action="append", default=[], help="lab ID; repeat to select multiple")
    parser.add_argument("--variant", help="one specific preset; requires exactly one --lab")
    parser.add_argument("--cli", type=Path, help="absolute path to trusted stock native executable")
    parser.add_argument("--expected-cli-sha256", help="trusted executable content pin")
    parser.add_argument("--expected-index-sha256", help="reviewed checked-in index content pin")
    args = parser.parse_args()
    raw = read_local(safe_relative(INDEX))
    index_pin = digest(raw)
    labs = index_schema(strict_json(raw))
    need(len(args.lab) == len(set(args.lab)) and all(valid_name(k) for k in args.lab),
         "invalid/duplicate lab filter")
    need(not args.variant or (len(args.lab) == 1 and valid_name(args.variant)), "variant requires one lab")
    selected = [x for x in labs if not args.lab or x["id"] in args.lab]
    need(not args.lab or len(selected) == len(args.lab), "unknown lab")
    selections = [(x, [v for v in x["variants"] if not args.variant or v["id"] == args.variant]) for x in selected]
    need(all(vs for _, vs in selections), "unknown variant")
    if args.mode == "list":
        need(not args.cli and not args.expected_cli_sha256, "list does not invoke a CLI")
        if args.expected_index_sha256 is not None:
            need(valid_pin(args.expected_index_sha256) and args.expected_index_sha256 == index_pin, "index SHA-256 mismatch")
        print(json.dumps({"index_sha256": index_pin, "fixture_kind": "synthetic",
                          "labs": [{"id": x["id"], "title": x["title"], "plan_sha256": x["plan_sha256"],
                                    "variants": [v["id"] for v in vs]} for x, vs in selections]}, ensure_ascii=False, indent=2))
        return
    need(valid_pin(args.expected_index_sha256) and args.expected_index_sha256 == index_pin,
         "reviewed index SHA-256 required")
    need(args.cli is not None and valid_pin(args.expected_cli_sha256), "trusted native executable/pin required")
    cli = checked_cli(args.cli, args.expected_cli_sha256)
    # First verify every selected lab's complete references and contracts
    # before a run mode invokes any formula. This keeps stale artifacts from
    # triggering a partial collection of test runs.
    inspections = []
    for lab, variants in selections:
        inspections.extend(inspect_or_run(cli, lab, variants, False))
    results = inspections
    if args.mode == "run":
        results = []
        for lab, variants in selections:
            results.extend(inspect_or_run(cli, lab, variants, True))
    need(digest(read_local(safe_relative(INDEX))) == index_pin, "index changed")
    print(json.dumps({"index_sha256": index_pin, "fixture_kind": "synthetic", "mode": args.mode,
                      "labs": len(selections), "variants": len(results), "results": results},
                     ensure_ascii=False, indent=2))


if __name__ == "__main__":
    try:
        main()
    except (CheckError, UnicodeError, RecursionError) as exc:
        print("Lab cookbook check refused: " + str(exc), file=sys.stderr)
        sys.exit(1)
