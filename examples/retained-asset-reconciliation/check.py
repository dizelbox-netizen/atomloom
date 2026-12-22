"""Exercise the exact stock Loom recipe and its portable form on isolated data."""
from __future__ import annotations

import json
from pathlib import Path
import subprocess
import sys
import tempfile


ROOT = Path(__file__).resolve().parent
BIN = Path(sys.argv[1]).resolve()
X = "a" * 64
Y = "b" * 64
Z = "c" * 64
A, B, C, D, E, F = ("warehouse:A", "mobile:B", "этаж:смета", "shelf:D", "lab:E", "lab:F")


def key(value):
    return {"key": value}


def ref(value, address):
    return {**key(value), "sha256": address}


def marked(value, address, state):
    return {**ref(value, address), "state": state}


def sample(accepted, prior_refs, current_refs):
    return {
        "accepted": [key(value) for value in accepted],
        "prior_refs": prior_refs,
        "current_refs": current_refs,
    }


def result(attachments, next_refs, unattached, content):
    return {
        "attachments": attachments,
        "next_refs": next_refs,
        "unattached": [key(value) for value in unattached],
        "new_content": [{"sha256": address} for address in content],
        "new_content_count": len(content),
    }


def encode(value):
    return json.dumps(value, ensure_ascii=False, separators=(",", ":")).encode()


def call(*args, bad=False):
    completed = subprocess.run([BIN, *args], check=False, capture_output=True, timeout=10)
    if bad:
        assert completed.returncode != 0 and completed.stdout == b"", completed
        error = json.loads(completed.stderr)
        assert error["code"] in {"invalid_input", "limit_exceeded", "conflict"}, error
        # Amount of supplied secret data never enters error messages.
        assert b"private-looking-value-never-echo" not in completed.stderr, error
        return b""
    assert completed.returncode == 0, completed.stderr
    return completed.stdout


def main():
    text = ROOT / "flow.loom"
    first = sample([A, B, C, D], [], [ref(B, Y), ref(A, X), ref(D, X)])
    assert json.loads((ROOT / "input.json").read_bytes()) == first
    workspace = {
        "format": "atomloom.studio.workspace", "version": 1,
        "formula": text.read_text(encoding="utf-8"),
        "inputs": (ROOT / "input.json").read_text(encoding="utf-8"),
    }
    assert json.loads((ROOT / "workspace.json").read_bytes()) == workspace
    plan = "cf15393dffab90ba4317addd175b87f3b6290ba1c33bb5c9760639c20d5764d3"
    contract = json.loads(call("check-workspace", ROOT / "workspace.json"))
    assert contract["plan_hash"] == plan
    with tempfile.TemporaryDirectory(prefix="atomloom-retained-assets-") as temporary:
        d = Path(temporary)
        portable = d / "flow.json"
        portable.write_bytes(call("compile-text", text))
        rendered = d / "roundtrip.loom"
        rendered.write_bytes(call("render-text", portable))
        assert call("compile-text", rendered) == portable.read_bytes()
        raw_input = d / "input.json"

        def both(value, expected=None, bad=False):
            raw_input.write_bytes(encode(value))
            data = call("run-text", text, "--input", raw_input, bad=bad)
            assert data == call("run", portable, "--input", raw_input, bad=bad)
            if bad:
                return None
            actual = json.loads(data)
            assert actual == expected, (actual, expected)
            assert isinstance(actual["new_content_count"], int) and not isinstance(actual["new_content_count"], bool)
            return actual

        expected_first = result(
            [marked(B, Y, "provided"), marked(A, X, "provided"), marked(D, X, "provided")],
            [ref(B, Y), ref(A, X), ref(D, X)], [C], [Y, X],
        )
        one = both(first, expected_first)
        assert json.loads(call("run-workspace", ROOT / "workspace.json", "--expect-plan", plan)) == expected_first
        second = sample([B, A, C, F, E], one["next_refs"], [ref(E, X), ref(A, Z), ref(F, Z)])
        expected_two = result(
            [marked(B, Y, "retained_missing"), marked(D, X, "retained_unobserved"),
             marked(E, X, "provided"), marked(A, Z, "provided"), marked(F, Z, "provided")],
            [ref(B, Y), ref(D, X), ref(E, X), ref(A, Z), ref(F, Z)], [C], [Z],
        )
        two = both(second, expected_two)
        repeat = dict(second, prior_refs=two["next_refs"])
        both(repeat, dict(expected_two, new_content=[], new_content_count=0))
        both(sample([], two["next_refs"], []), result(
            [marked(row["key"], row["sha256"], "retained_unobserved") for row in two["next_refs"]],
            two["next_refs"], [], [],
        ))
        both(sample([], [], []), result([], [], [], []))

        # Opaque keys are exact strings, not interpreted by the formula.
        unusual = ["é" * 128, "a:\nb", "a:b", " a:b", "x\0y"]
        both(sample(unusual, [], [ref(k, X) for k in unusual]),
             result([marked(k, X, "provided") for k in unusual], [ref(k, X) for k in unusual], [], [X]))
        raw_input.write_bytes(encode(second))
        stats = json.loads(call("run-stats", text, "--input", raw_input))
        assert stats["native_calls"] > 0 and stats["schema"] == 1
        assert stats["step_budget_used"] > 0

        max_refs = [ref(str(i), X) for i in range(256)]
        both(sample([], max_refs, []),
             result([marked(row["key"], X, "retained_unobserved") for row in max_refs], max_refs, [], []))
        for invalid in [
            sample(["é" * 129], [], []), sample([""], [], []), sample([16], [], []),
            sample([A, A], [], []), sample([], [ref(A, X), ref(A, Y)], []),
            sample([A], [], [ref(A, X), ref(A, X)]),
            sample([A], [], [ref(B, X)]), sample([A], [], [ref(A, X.upper())]),
            sample([A], [], [ref(A, X + "\n")]), sample([A], [], [ref(A, None)]),
            sample([A], [{"key": A}], []),
            sample([A], [{"key": A, "sha256": X, "asset_bytes": "private-looking-value-never-echo"}], []),
            {"accepted":[{"key": A, "other":None}], "prior_refs":[], "current_refs":[]},
            sample([str(i) for i in range(257)], [], []),
            sample(["new"], max_refs, [ref("new", X)]), # total 257 even though each input is in bounds
        ]:
            both(invalid, bad=True)
    print("Retained asset references: 2 scans, repeat/absence, exact opaque keys, cross-ID dedup, 256 refs and 15 refusals in text and portable JSON.")


if __name__ == "__main__":
    main()
