"""Check stock bounded document readiness against an independent set model."""
from copy import deepcopy
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory

HERE = Path(__file__).resolve().parent
SOURCE = HERE / "flow.loom"
PLAN = "45af65506d394b5b9fe5622fa071dd49d00d8a9ef33136173d28da4b71c7320e"


def call(*args, refusal=False):
    run = subprocess.run([CLI, *args], capture_output=True, timeout=15)
    if refusal:
        assert run.returncode == 1 and not run.stdout and b"private-malformed-synthetic" not in run.stderr
        assert json.loads(run.stderr)["code"] in ("conflict", "invalid_input", "policy_denied")
        return None
    assert run.returncode == 0 and not run.stderr, run.stderr
    return run.stdout


def oracle(body):
    # Synchronous set rounds; no host use of joins, group counts, or branch internals.
    known_order = dict.fromkeys(row["token"] for row in body["seeds"])
    dependencies = {row["rule"]: set() for row in body["rules"]}
    for req in body["prerequisites"]:
        dependencies[req["rule"]].add(req["token"])
    for i in range(1, 5):
        before = set(known_order)
        ready = [r["token"] for r in body["rules"] if dependencies[r["rule"]] <= before]
        known_order.update(dict.fromkeys(ready))
        saturated = set(known_order) == before
        if saturated:
            break
    waiting = [r for r in body["rules"] if r["token"] not in known_order]
    waiting_keys = {r["rule"] for r in waiting}
    return {
        "known": [{"token": t} for t in known_order],
        "rounds": i,
        "saturated": saturated,
        "unresolved": [{"token": t} for t in dict.fromkeys(r["token"] for r in waiting)],
        "missing": [r for r in body["prerequisites"] if r["rule"] in waiting_keys and r["token"] not in known_order],
    }


def verify(tmp):
    portable = tmp / "flow.loom.json"
    portable.write_bytes(call("compile-text", SOURCE))
    assert json.loads(call("contract-text", SOURCE))["plan_hash"] == PLAN
    assert json.loads(call("contract", portable))["plan_hash"] == PLAN
    base = json.loads((HERE / "input.json").read_bytes())

    def run(body, refusal=False):
        inp = tmp / "inputs.json"
        inp.write_text(json.dumps(body))
        a = call("run-text", SOURCE, "--input", inp, refusal=refusal)
        b = call("run", portable, "--input", inp, refusal=refusal)
        if refusal:
            return
        assert a == b, "text and portable differ"
        observed = json.loads(a)
        assert observed == oracle(body)
        return observed

    primary = run(base)
    assert primary == {
        "known":[{"token":t} for t in ("raw.csv","owner-confirmation","normalized","validated","exportable")],
        "rounds":4, "saturated":True, "unresolved":[{"token":"cycle-left"},{"token":"cycle-right"}],
        "missing":[{"rule":"left-cycle","token":"cycle-right"},{"rule":"right-cycle","token":"cycle-left"}],
    }
    blocked = deepcopy(base)
    blocked["seeds"].pop()
    waiting = run(blocked)
    assert waiting["rounds"] == 2 and waiting["saturated"]
    assert {"rule":"check","token":"owner-confirmation"} in waiting["missing"]
    assert {"token":"validated"} not in waiting["known"]

    capped = deepcopy(base)
    capped["rules"] += [{"rule":"publish-preview","token":"previewable"}, {"rule":"store-preview","token":"storable"}]
    capped["prerequisites"] += [{"rule":"publish-preview","token":"exportable"}, {"rule":"store-preview","token":"previewable"}]
    partial = run(capped)
    assert partial["rounds"] == 4 and not partial["saturated"]
    assert {"token":"previewable"} in partial["known"] and {"token":"storable"} in partial["unresolved"]
    # At cap an unresolved head can already have all its prerequisites: the
    # fifth round was not evaluated. Do not invent a missing prerequisite.
    assert not any(row["rule"] == "store-preview" for row in partial["missing"])

    axiom = {"seeds":[],"rules":[{"rule":"axiom","token":"manifest"}],"prerequisites":[]}
    assert run(axiom) == {"known":[{"token":"manifest"}],"missing":[],"unresolved":[],"saturated":True,"rounds":2}
    assert run({"seeds":[],"rules":[],"prerequisites":[]})["rounds"] == 1
    for table, row in (
        ("seeds", base["seeds"][0]), ("rules", base["rules"][0]),
        ("prerequisites", base["prerequisites"][0]),
        ("prerequisites", {"rule":"unknown-rule","token":"raw.csv"}),
        ("seeds", {"token":"private-malformed-synthetic","extra":True}),
        ("rules", {"rule":"private-malformed-synthetic","token":9}),
        ("prerequisites", {"rule":"from-csv","token":"bad\nname"}),
    ):
        altered = deepcopy(base)
        altered[table].append(row)
        run(altered, refusal=True)
    oversized = deepcopy(base)
    oversized["seeds"] = [{"token":f"s{i}"} for i in range(65)]
    run(oversized, refusal=True)
    print("Document readiness: native text/portable agree with set oracle; OR, AND, cycles, cap, strict admission.")


if __name__ == "__main__":
    CLI = Path(sys.argv[1]).resolve(strict=True)
    with TemporaryDirectory(prefix="atomloom-iterative-doc-readiness-") as temp:
        verify(Path(temp))
