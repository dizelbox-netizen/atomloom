"""Verify pinned synthetic sources and locked replay without a socket."""
from hashlib import sha256
import json
from pathlib import Path
import subprocess
import sys
import tempfile

if not __debug__:
    raise SystemExit("optimized Python is not supported")

root = Path(__file__).resolve().parent
cli = Path(sys.argv[1]).resolve(strict=True)


def load(name):
    return json.loads((root / name).read_bytes())


def run(*args):
    return json.loads(subprocess.run(
        [cli, *args], capture_output=True, timeout=15, check=True
    ).stdout)


for name, pin in {
    "reconcile-input.json": "7fc896c576f5164855ad241dfc4df24fb761f57bddd59c4b40c0dadae7eb1f99",
    "stored-result.json": "0a27b82255783c7f1f974c854708d9a45a589a22b33fc8aaa798851cb420588a",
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
preset = load("app.json")["operations"]["demo.listings.saved@1.0.0"]["steps"][0]["with"]
assert preset["object"]["value"]["saved"] == stored
cases = load("replay.json")["cases"]
assert cases[1]["input"] == stored
assert len(cases) == 3 and cases[2]["expected"] == stored
assert all(c["expected"] == (root / "expected.html").read_text(encoding="utf-8") for c in cases[:2])
assert "Синтетика &lt;пример&gt; &amp; &#34;кавычки&#34;" in cases[0]["expected"]
assert run("verify-app-lock", manifest, "--lock", lock) == {"status": "unchanged", "changed": []}
report = run("replay-app", manifest, suite, "--lock", lock)
assert report == {"passed": True, "cases": 3, "mismatches": []}, report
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
print("Synthetic listings board: pinned reconciliation, exact RUB, 3/3 locked replay, same-size drift refused.")
