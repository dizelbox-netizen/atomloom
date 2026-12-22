"""Compare the declared synthetic fixture against a pairwise Python oracle."""
import sys

if sys.flags.optimize:
    raise SystemExit("Checker requires Python without optimization")

import argparse
import hashlib
import json
import re
from pathlib import Path

HERE = Path(__file__).resolve().parent
FIELDS = (("site", "site_code", str), ("revision", "release", int), ("live", "enabled", bool))
ISSUES = ("missing_field", "null_field", "type_mismatch", "invalid_value")


def oracle(sample):
    def inspect(row, reference):
        cells = []
        for i, (child, parent, kind) in enumerate(FIELDS, 1):
            field = parent if reference else child
            if field not in row:
                return "missing_field", i, None
            value = row[field]
            if value is None:
                return "null_field", i, None
            if type(value) not in (str, int, bool):
                return "invalid_value", i, None
            if type(value) is not kind:
                return "type_mismatch", i, None
            cells.append(value)
        return None, None, tuple(cells)

    child = dict.fromkeys((*ISSUES, "no_match", "unique_match", "duplicate_match"), 0)
    reference = dict.fromkeys((*ISSUES, "valid"), 0)
    witnesses, good = [], []
    for i, row in enumerate(sample["references"], 1):
        issue, key, cells = inspect(row, True)
        reference[issue or "valid"] += 1
        if issue:
            witnesses.append(dict(side="reference", row=i, status=issue, key_index=key, match_count=None))
        else:
            good.append(cells)
    duplicate_groups = sum(good.count(cells) > 1 and cells not in good[:i] for i, cells in enumerate(good))
    for i, row in enumerate(sample["children"], 1):
        issue, key, cells = inspect(row, False)
        matches = None if issue else good.count(cells)
        issue = issue or ("no_match" if not matches else "unique_match" if matches == 1 else "duplicate_match")
        child[issue] += 1
        witnesses.append(dict(side="child", row=i, status=issue, key_index=key, match_count=matches))
    limit = sample["witness_limit"]
    return dict(audit=dict(child_counts=child, reference_counts=reference, duplicate_reference_groups=duplicate_groups,
                           witness_total=len(witnesses), witnesses=witnesses[:limit], truncated=len(witnesses) > limit))


def canonical(value):
    return json.dumps(value, ensure_ascii=False, sort_keys=True, separators=(",", ":"))


def main():
    cli = argparse.ArgumentParser(description=__doc__)
    cli.add_argument("binary", type=Path, nargs="?")
    cli.add_argument("--binary-sha256")
    args = cli.parse_args()
    raw = (HERE / "input.json").read_bytes()
    sample = json.loads(raw)
    want = json.loads((HERE / "expected.json").read_bytes())
    assert canonical(oracle(sample)) == canonical(want)
    if args.binary is None and args.binary_sha256 is None:
        print("PASS handwritten expected agrees with independent pairwise Python oracle only")
        return
    if (args.binary is None or not args.binary.is_absolute() or args.binary.is_symlink()
            or not args.binary.is_file() or not args.binary_sha256
            or not re.fullmatch("[0-9a-f]{64}", args.binary_sha256)):
        raise SystemExit("Supply a trusted absolute loomtext path and exact SHA-256")
    with args.binary.open("rb") as binary:
        digest = hashlib.sha256()
        for data in iter(lambda: binary.read(1 << 20), b""):
            digest.update(data)
    if digest.hexdigest() != args.binary_sha256:
        raise SystemExit("Unexpected loomtext SHA-256")
    from atomloom_text import TextEngine
    e = TextEngine(str(args.binary))
    text = (HERE / "flow.loom").read_bytes()
    portable = e.compile_text(text)
    assert e.validate_text(text, raw).plan_hash == e.validate_json(portable, raw).plan_hash
    for cap in (0, 1, 8, 64):
        sample["witness_limit"] = cap
        data = canonical(sample).encode()
        target = canonical(oracle(sample))
        assert canonical(e.run_text(text, data)) == target == canonical(e.run_json(portable, data))
    print("PASS text and portable executions match independent Python and handwritten oracle")


if __name__ == "__main__":
    main()
