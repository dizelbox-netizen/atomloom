"""Verify pinned synthetic sources and locked replay without a socket."""
from hashlib import sha256
import json
from pathlib import Path
import subprocess
import sys
import tempfile

root = Path(__file__).resolve().parent
cli = Path(sys.argv[1]).resolve(strict=True)


def load(name):
    return json.loads((root / name).read_bytes())


def run(*args):
    return json.loads(subprocess.run(
        [cli, *args], capture_output=True, timeout=15, check=True
    ).stdout)


for name, pin in {
    "reconcile-input.json": "eff2fe512f2f0b7ca68313d35aa4397dd2aa622e0e8235b6664043a4730a2116",
    "stored-result.json": "7d452334d082eb26e86bc04aba2f5ae8ea41aa0540cf77995622f47b949aa3a6",
}.items():
    assert sha256((root / name).read_bytes()).hexdigest() == pin

stored = load("stored-result.json")
assert run("run", root / "reconcile.loom.json", "--input", root / "reconcile-input.json") == {"result": stored}
rows = {r["external_id"]: r for r in stored["state"]["listings"]}
assert [p["price"]["minor"] for p in rows["02"]["price_history"]] == [9007199254740992, 9007199254740993]
assert rows["03"]["status"] == "missing" and rows["03"]["last_seen"] == 100
assert rows["04"]["status"] == "sold_confirmed" and rows["04"]["last_seen"] == 200
assert [(e["external_id"], e["kind"]) for e in stored["events"]] == [
    ("01", "new"), ("02", "changed"), ("03", "missing"), ("04", "sold_confirmed"),
]
manifest, lock, suite = (root / name for name in ["app.json", "app.lock.json", "replay.json"])
preset = load("app.json")["operations"]["demo.listings.preset@1.0.0"]["steps"][0]["with"]
assert {k: v["value"] for k, v in preset.items()} == stored
cases = load("replay.json")["cases"]
assert cases[1]["input"] == stored
assert all(c["expected"] == (root / "expected.html").read_text() for c in cases)
assert run("verify-app-lock", manifest, "--lock", lock) == {"status": "unchanged", "changed": []}
report = run("replay-app", manifest, suite, "--lock", lock)
assert report == {"passed": True, "cases": 2, "mismatches": []}, report
with tempfile.TemporaryDirectory(prefix="atomloom-listings-board-") as d:
    modified = Path(d) / "app.json"
    original = manifest.read_bytes()
    changed = original.replace(b"9007199254740993", b"9007199254740994", 1)
    assert changed != original and len(changed) == len(original)
    modified.write_bytes(changed)
    rejected = subprocess.run(
        [cli, "replay-app", modified, suite, "--lock", lock],
        capture_output=True, timeout=15, check=False,
    )
    assert rejected.returncode != 0 and not rejected.stdout
    assert json.loads(rejected.stderr)["code"] == "conflict", rejected.stderr
print("Synthetic listings board: pinned reconciliation, exact RUB, 2/2 locked replay, same-size drift refused.")
