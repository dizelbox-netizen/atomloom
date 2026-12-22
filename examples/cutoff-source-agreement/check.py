"""Independent hand oracle for two synthetic recorded instrument histories."""
import copy
from hashlib import sha256
import json
from pathlib import Path
import subprocess
import sys
import tempfile

HERE = Path(__file__).resolve().parent
PLAN = "a316696b80ba72b9996ee78191ea379e063d9c70cb7d5544c4534d22dc64e8e2"


def check(binary, scratch):
    flow = HERE / "flow.loom"
    source_input = (HERE / "input.json").read_bytes()
    fixture = json.loads(source_input)
    workspace = HERE / "workspace.json"
    workspace_bytes = workspace.read_bytes()
    workspace_hash = "d410bc7c158dc5cc75bf6b47a41555bcec388cc3a281f017e8aeb265264e83f6"
    assert sha256(workspace_bytes).hexdigest() == workspace_hash
    assert json.loads(workspace_bytes) == {
        "format": "atomloom.studio.workspace", "version": 1, "formula": flow.read_text(),
        "inputs": source_input.decode(),
    }

    def cli(*args, denied=False):
        result = subprocess.run([binary, *args], stdin=subprocess.DEVNULL, capture_output=True,
                                timeout=15, cwd=scratch)
        if denied:
            assert result.returncode == 1 and not result.stdout
        else:
            assert result.returncode == 0 and not result.stderr, result.stderr
        return result.stdout

    assert json.loads(cli("contract-text", flow))["plan_hash"] == PLAN
    portable = scratch / "portable.json"
    portable.write_bytes(cli("compile-text", flow))
    sample = scratch / "sample.json"

    def execute(data, denied=False):
        sample.write_text(json.dumps(data), encoding="utf-8")
        raw = cli("run-text", flow, "--input", sample, denied=denied)
        assert cli("run", portable, "--input", sample, denied=denied) == raw
        if not denied:
            assert b'"reading"' not in raw
            return json.loads(raw)["review"]

    decision_pins = [
        {"id": "before", "key": "meter", "at": 19},
        {"id": "publication", "key": "meter", "at": 20},
        {"id": "correction", "key": "meter", "at": 21},
        {"id": "modes", "key": "spare", "at": 21},
        {"id": "aged", "key": "meter", "at": 41},
    ]

    def verdict(key, status, known=(), null=(), missing=(), absent=()):
        return dict(key=key, status=status, known_sources=list(known), null_sources=list(null),
                    missing_field_sources=list(missing), not_supplied_sources=list(absent))

    expected = dict(zip((d["id"] for d in decision_pins), [
        verdict("before", "insufficient", known=["A"], absent=["B"]),
        verdict("publication", "disagrees", known=["A", "B"]),
        verdict("correction", "agrees", known=["A", "B"]),
        verdict("modes", "insufficient", null=["A"], missing=["B"]),
        None,
    ]))
    golden = [dict(decision=d, agreement=expected[d["id"]]) for d in decision_pins]
    assert execute(fixture) == golden
    assert cli("run-workspace", workspace, "--expect-plan", PLAN, "--expect-workspace",
               workspace_hash) == cli("run-text", flow, "--input", HERE / "input.json")
    hi, lo = (1 << 63) - 1, -(1 << 63)
    last_valid = {"id": "max_age", "key": "meter", "at": -1}
    first_stale = dict(last_valid, id="expired", at=0)
    early_a = {"key": "meter", "observed": lo, "available": lo, "reading": hi}
    early_b = dict(early_a, reading=hi - 1)
    assert execute(dict(decisions=[last_valid, first_stale], source_a=[early_a],
                        source_b=[early_b], max_age=hi)) == [
        dict(decision=last_valid, agreement=verdict("max_age", "disagrees", known=["A", "B"])),
        dict(decision=first_stale, agreement=None),
    ]
    assert execute(dict(fixture, decisions=fixture["decisions"][::-1], source_a=fixture["source_a"][::-1],
                        source_b=fixture["source_b"][::-1])) == golden[::-1]
    assert execute(dict(fixture, source_b=fixture["source_b"] + [
        {"key": "meter", "observed": 29, "available": 99, "reading": -1}])) == golden
    at_age = {"id": "age-boundary", "key": "meter", "at": 40}
    assert execute(dict(fixture, decisions=[at_age])) == [
        dict(decision=at_age, agreement=verdict("age-boundary", "agrees", known=["A", "B"]))]
    assert execute(dict(fixture, decisions=[])) == []
    assert len(execute(dict(fixture, decisions=[dict(at_age,id=f"cut{i}") for i in range(16)]))) == 16
    for invalid in (
        dict(fixture, decisions=[dict(at_age,id=f"cut{i}") for i in range(17)]),
        dict(fixture, decisions=[at_age, at_age]),
        dict(fixture, decisions=[dict(at_age,id="")]),
        dict(fixture, decisions=[dict(at_age,key=7)]),
        dict(fixture, source_a=[dict(key="meter",observed=i,available=i) for i in range(65)]),
        dict(fixture, source_a=fixture["source_a"] + [fixture["source_a"][0]]),
        dict(fixture, decisions=[], source_b=[dict(key="meter",observed=10,available=9)]),
        dict(fixture, source_a=fixture["source_a"] + [dict(key="meter",observed=99,available=99,reading="7")]),
        dict(fixture, source_a=[dict(key="meter",observed=10,available=10,reading=True)]),
        dict(fixture, source_a=[dict(key="meter",observed=10,available=10,unexpected=7)]),
        dict(fixture, max_age=-1),
    ):
        execute(copy.deepcopy(invalid), denied=True)


if __name__ == "__main__":
    if len(sys.argv) != 2:
        raise SystemExit("usage: check.py TRUSTED_ATOMLOOM")
    with tempfile.TemporaryDirectory(prefix="atomloom-cutoff-agreement-") as tmp:
        check(Path(sys.argv[1]).resolve(strict=True), Path(tmp))
    print("Cutoff agreement: independent exact oracle, boundaries and no reading disclosure.")
