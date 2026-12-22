"""Measure three real plans, then rank only complete rows through a formula."""
import json
from pathlib import Path
import subprocess
import sys
import tempfile

binary = Path(sys.argv[1]).resolve(strict=True)
fixture = Path(__file__).resolve().parent
cache = fixture.parent / "cache-candidate-replay"
baseline, covered, shortcut = cache / "incumbent.loom", fixture.parent / "text-step-cache" / "flow.loom", fixture / "static.loom"


def run(*args):
    result = subprocess.run([binary, *args], capture_output=True, timeout=15, check=False)
    assert result.returncode == 0 and not result.stderr, result.stderr.decode()
    return json.loads(result.stdout)


report = run("benchmark-drafts", cache / "contract.json", cache / "cases.json", baseline, covered, shortcut)
assert report["status"] == "draft_benchmark" and report["cases"] == 4
old, new, zero = report["candidates"]
assert old["correct"] == new["correct"] == 4 and zero["correct"] == 1
assert [row["native_calls"] for row in (old, new, zero)] == [8, 4, 0]
assert all(row["status"] == "draft" and row["comparable"] for row in report["candidates"])
with tempfile.TemporaryDirectory(prefix="atomloom-benchmark-") as where:
    data = Path(where) / "benchmarked.json"
    incomplete = {"status": "draft", "correct": 3, "wrong": 0, "failed": 1, "comparable": False}
    data.write_text(json.dumps({"candidates": [*report["candidates"], incomplete]}), encoding="utf-8")
    frontier = run("run-text", fixture / "frontier.loom", "--input", data)
    assert frontier == {"frontier": [new, zero], "omitted": [incomplete]}
print("Three drafts measured: 4/4 at 8 calls, 4/4 at 4, 1/4 at 0; keep the last two as tradeoffs, promote none.")
