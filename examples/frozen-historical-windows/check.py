#!/usr/bin/env python3
"""Exercise the native historical windows CLI with closed, fictional inputs."""
import hashlib
import json
import os
import re
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory

if not __debug__:
    raise SystemExit("run this check without Python optimization")
if (len(sys.argv) != 4 or not Path(sys.argv[1]).is_absolute() or
        sys.argv[2] != "--expected-cli-sha256" or not re.fullmatch(r"[0-9a-f]{64}", sys.argv[3])):
    raise SystemExit("usage: check.py /absolute/path/to/atomloom --expected-cli-sha256 SHA256")
CLI = Path(sys.argv[1]).resolve(strict=True)
if not CLI.is_file() or not os.access(CLI, os.X_OK):
    raise SystemExit("expected a trusted regular executable")
binary_hash = hashlib.sha256()
with CLI.open("rb") as binary:
    for chunk in iter(lambda: binary.read(1 << 20), b""):
        binary_hash.update(chunk)
if binary_hash.hexdigest() != sys.argv[3]:
    raise SystemExit("native CLI digest mismatch")


def digest(data):
    return hashlib.sha256(data).hexdigest()


def raw(doc):
    return (json.dumps(doc, separators=(",", ":")) + "\n").encode("utf-8")


def pinned(path):
    return [str(path), digest(path.read_bytes())]


with TemporaryDirectory(prefix="atomloom-historical-cli-") as folder:
    root = Path(folder)

    def run(*args, code=None):
        p = subprocess.run([CLI, *args], cwd=root, stdin=subprocess.DEVNULL,
                           capture_output=True, timeout=12, check=False)
        if code is None:
            assert p.returncode == 0 and not p.stderr, p.returncode
            return p.stdout
        assert p.returncode == 1 and not p.stdout, p.returncode
        error = json.loads(p.stderr)
        assert error["code"] == code and "private-toy-shape" not in p.stderr.decode(), error

    def save(name, value):
        path = root / name
        path.write_bytes(value)
        return path

    def formula(name, field):
        src = (f'loom 1; formula {name}; input sample:object; '
               f'let field=object.get_string@1.0.0(object=$inputs.sample,field="{field}"); '
               f'let value=integer.parse_decimal@1.0.0(text=$steps.field); output a=$steps.value;')
        path = save(name + ".loom", src.encode())
        inspected = json.loads(run("contract-text", str(path)))
        return [*pinned(path), inspected["plan_hash"]]

    contract = save("contract.json", raw({"description": "fictional archived readings",
                    "inputs": {"sample": "object"}, "outputs": {"a": "int64"},
                    "allow": ["object.get_string@1.0.0", "integer.parse_decimal@1.0.0"]}))
    incumbent, candidate = formula("incumbent", "old"), formula("candidate", "new")
    roster = ["--incumbent", *incumbent, "--candidate", *candidate]
    con = ["--contract", *pinned(contract)]

    # The candidate roster is locked before creating case and oracle data.
    frozen = save("frozen.json", run("freeze-draft-shortlist", "--profile", "v1", *con, *roster))
    toy = [("a", "1", "1", 1), ("b", "2", "3", 3), ("c", "fault-a", "fault-b", 3),
           ("d", "4", "4", 4), ("e", "5", "6", 5), ("f", "7", "7", 8)]
    suite = [{"case_id": k, "input": {"sample": {"old": left, "new": right}}, "expected": {"a": expected}}
             for k, left, right, expected in toy]
    cases = save("cases.json", raw(suite))
    meta = [{"case_id": row[0], "family": "first" if i < 3 else "second",
             "feature_available": at, "decision": at, "label_available": at + 1}
            for i, (row, at) in enumerate(zip(toy, (0, 4, 9, 10, 13, 19)))]
    windows_doc = {"schema": 1, "profile": "historical-draft-windows-v1", "evaluation_cutoff": 20,
                   "windows": [{"start": 0, "end": 10, "cases": meta[:3]},
                               {"start": 10, "end": 20, "cases": meta[3:]}]}
    windows = save("windows.json", raw(windows_doc))
    prefix = ["replay-frozen-draft-windows", "--profile", "v1", "--frozen", *pinned(frozen), *con]

    def flags(window_file, case_args):
        return [*prefix, "--windows", *pinned(window_file), "--cases", *case_args, *roster]

    def side(plan, counts):
        correct, wrong, failed = counts
        return {"status": "draft", "plan_hash": plan, "static_steps": 2,
                "correct": correct, "wrong": wrong, "failed": failed}

    blocks = [
        (1, (1, 1, 1), (2, 0, 1), 0, 1, [[1, 0, 0], [1, 0, 0], [0, 0, 1]]),
        (2, (2, 1, 0), (1, 2, 0), 1, 0, [[1, 1, 0], [0, 1, 0], [0, 0, 0]]),
    ]
    expected = {"schema": 1, "status": "historical_draft_windows", "contract_sha256": pinned(contract)[1],
                "frozen_sha256": pinned(frozen)[1], "windows_sha256": pinned(windows)[1],
                "cases_sha256": pinned(cases)[1], "incumbent_source_sha256": incumbent[1],
                "incumbent_plan_sha256": incumbent[2], "candidate_source_sha256": candidate[1],
                "candidate_plan_sha256": candidate[2],
                "windows": [{"window": index, "comparison": {"status": "draft_comparison", "cases": 3,
                            "incumbent": side(incumbent[2], old), "candidate": side(candidate[2], new),
                            "output_disagreements": 1, "execution_disagreements": 0,
                            "regressions": reg, "improvements": imp}, "cross_counts": cross}
                            for index, old, new, reg, imp, cross in blocks]}
    result = run(*flags(windows, pinned(cases)))
    assert json.loads(result) == expected and b"sample" not in result and b"family" not in result
    missing = [str(root / "must-not-open.json"), "0" * 64]
    run(*flags(windows, missing), code="source_unavailable")  # Admitted pair does reach its reader.
    linked = root / "linked-cases.json"
    linked.symlink_to(cases.name)
    run(*flags(windows, [str(linked), pinned(cases)[1]]), code="source_unavailable")
    windows_doc["windows"][1]["cases"][-1]["feature_available"] = 20
    future = save("future.json", raw(windows_doc))
    run(*flags(future, missing), code="invalid_input")  # Bad later metadata beats missing oracle.
    stale = flags(windows, missing)
    stale[-1] = "a" * 64
    run(*stale, code="conflict")  # Well-shaped stale semantic plan beats missing oracle.
    run(*flags(windows, [str(cases), "0" * 64]), code="conflict")
    suite[-1]["expected"]["a"] = "private-toy-shape"
    malformed = save("malformed.json", raw(suite))
    run(*flags(windows, pinned(malformed)), code="invalid_input")
    run(*flags(windows, pinned(cases)), "--execute", code="invalid_input")
    print("Historical replay: two exact separate windows, opposite changes, seven redacted refusals.")
