"""Exercise the stock CLI in distinct local processes, without a worker."""
import json
from pathlib import Path
import subprocess
import sys
import tempfile

cli = Path(sys.argv[1]).resolve(strict=True)


def call(*args, reject=None):
    result = subprocess.run([cli, *args], capture_output=True, timeout=16)
    if reject is not None:
        assert result.returncode == 1 and not result.stdout, result
        assert json.loads(result.stderr)["code"] == reject, result.stderr
        return None
    assert result.returncode == 0 and not result.stderr, result.stderr
    return json.loads(result.stdout)


def write(path, value):
    path.write_text(json.dumps(value), encoding="utf-8")


with tempfile.TemporaryDirectory(prefix="atomloom-prefix-") as tmp:
    root = Path(tmp)
    formula, drift, inputs = (root / n for n in ("flow.json", "drift.json", "input.json"))
    store, absent = (root / n for n in ("store", "absent"))
    step = lambda name, ref: {
        "id": name, "use": "integer.add@1.0.0",
        "with": {"left": {"ref": ref}, "right": {"value": 1}},
    }
    doc = {
        "schema": 1, "name": "restart-proof", "inputs": {"n": "int64"},
        "steps": [step("one", "inputs.n"), step("two", "steps.one"), step("three", "steps.two")],
        "outputs": {"answer": {"ref": "steps.three"}},
    }
    write(formula, doc)
    doc["steps"][1]["with"]["right"]["value"] = 0
    write(drift, doc)
    write(inputs, {"n": (1 << 63) - 4})
    plan = call("validate", formula)["hash"]
    other_plan = call("validate", drift)["hash"]
    assert plan != other_plan

    def addr(directory):
        return ("--store", directory, "--id", "sample")

    def start(directory, expected):
        return ("checkpoint-start", formula, *addr(directory), "--expect-plan", expected,
                "--input", inputs, "--steps", "3", "--bytes", "2048", "--retries", "1",
                "--timeout-ms", "2000")

    def advance(source, directory, expected, rev):
        return ("checkpoint-advance", source, *addr(directory), "--expect-plan", expected,
                "--revision", str(rev))

    def status(rev, completed, done):
        return {"id": "sample", "plan_sha256": plan, "revision": rev, "completed": completed,
                "total": 3, "done": done}

    call(*start(absent, "0" * 64), reject="conflict")
    call(*advance(formula, absent, plan, 1), reject="source_unavailable")
    assert not absent.exists()

    assert call(*start(store, plan)) == status(1, 0, False)
    assert call(*advance(formula, store, plan, 1)) == status(2, 1, False)
    persisted = store / "state.json"
    snapshot = persisted.read_bytes()
    call("checkpoint-result", *addr(store), reject="source_unavailable")
    call(*advance(formula, store, plan, 1), reject="conflict")
    call(*advance(drift, store, other_plan, 2), reject="invalid_version")
    assert call("checkpoint-status", *addr(store)) == status(2, 1, False)
    assert persisted.read_bytes() == snapshot

    # Advancing never reopens the original caller input path.
    inputs.unlink()
    assert call(*advance(formula, store, plan, 2)) == status(3, 2, False)
    assert call(*advance(formula, store, plan, 3)) == status(4, 3, True)
    terminal = persisted.read_bytes()
    assert call("checkpoint-result", *addr(store)) == {"answer": (1 << 63) - 1}
    assert call("checkpoint-status", *addr(store)) == status(4, 3, True)
    call(*advance(formula, store, plan, 4), reject="conflict")
    assert persisted.read_bytes() == terminal
    write(inputs, {"n": (1 << 63) - 4})
    assert call("run", formula, "--input", inputs) == call("checkpoint-result", *addr(store))

print("Checkpoint CLI: 3 steps across processes, exact MaxInt64, stale and plan drift refused without state changes.")
