"""Exercise whole-step FOLD/SCAN commits through a trusted stock CLI."""
import json
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile

if len(sys.argv) != 2:
    raise SystemExit("usage: smoke.py TRUSTED_ATOMLOOM_BINARY")
cli = Path(sys.argv[1]).resolve(strict=True)
here = Path(__file__).resolve().parent


def command(*args, reject=None):
    run = subprocess.run([cli, *args], stdin=subprocess.DEVNULL,
                         capture_output=True, timeout=15)
    if reject:
        assert run.returncode == 1 and not run.stdout and json.loads(run.stderr)["code"] == reject
        return None
    assert run.returncode == 0 and not run.stderr, run.stderr
    return run.stdout


def call(*args, **kwargs):
    raw = command(*args, **kwargs)
    return json.loads(raw) if raw is not None else None


with tempfile.TemporaryDirectory(prefix="atomloom-fold-scan-") as directory:
    root = Path(directory)
    source, portable, inputs = (root / part for part in ("flow.loom", "flow.json", "input.json"))
    high, low = root / "ample", root / "limited"
    shutil.copyfile(here / "flow.loom", source)
    shutil.copyfile(here / "input.json", inputs)
    portable.write_bytes(command("compile-text", source))
    plan = call("validate", portable)["hash"]
    expected = json.loads((here / "expected.json").read_bytes())
    assert call("run", portable, "--input", inputs) == expected
    # Each of six reducer applications charges one nested dispatch and
    # two native calls; thus 12 admits the whole fold and one scan item.
    assert call("run-stats", portable, "--input", inputs)["step_budget_used"] == 18

    def addr(store):
        return ["--store", store, "--id", "stocktake"]

    def start(store, budget):
        return call("checkpoint-start", source, *addr(store), "--expect-plan", plan,
                    "--input", inputs, "--steps", str(budget), "--bytes", "8192",
                    "--retries", "1", "--timeout-ms", "2000")

    def advance(store, formula, rev, **kwargs):
        return call("checkpoint-advance", formula, *addr(store), "--expect-plan", plan,
                    "--revision", str(rev), **kwargs)

    def status(rev, completed, done):
        return {"id": "stocktake", "plan_sha256": plan, "revision": rev,
                "completed": completed, "total": 2, "done": done}

    for store, budget in ((high, 18), (low, 12)):
        assert start(store, budget) == status(1, 0, False)
        assert advance(store, source, 1) == status(2, 1, False)
        call("checkpoint-result", *addr(store), reject="source_unavailable")

    # Subsequent processes reopen the store with just the equivalent JSON.
    source.unlink()
    inputs.unlink()
    assert advance(high, portable, 2) == status(3, 2, True)
    out = call("checkpoint-result", *addr(high))
    assert out == expected and type(out["balance"]) is int
    assert all(type(x) is int for x in out["balances"])

    record = low / "state.json"
    frozen = record.read_bytes()
    for _ in range(2):
        advance(low, portable, 2, reject="limit")
        assert call("checkpoint-status", *addr(low)) == status(2, 1, False)
        call("checkpoint-result", *addr(low), reject="source_unavailable")
        assert record.read_bytes() == frozen
print("Checkpoint FOLD/SCAN: whole steps survive process restart; mid-SCAN limit leaves no partial commit.")
