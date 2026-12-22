"""Render a current committed registry snapshot, not the board's preset."""
from hashlib import sha256
import json
from pathlib import Path
import subprocess
import sys
import tempfile

cli = Path(sys.argv[1]).resolve(strict=True)
fixtures = Path(__file__).resolve().parent
board = fixtures.parent / "regional-listings-board"


def call(*args, reject=None):
    p = subprocess.run([cli, *args], capture_output=True, timeout=20)
    if reject:
        assert p.returncode == 1 and not p.stdout, p
        assert json.loads(p.stderr)["code"] == reject, p.stderr
        return None
    assert p.returncode == 0 and not p.stderr, p.stderr
    return json.loads(p.stdout)


with tempfile.TemporaryDirectory(prefix="atomloom-listing-report-") as tmp:
    store = Path(tmp) / "registry"
    app, lock = board / "app.json", board / "app.lock.json"
    pin = sha256(lock.read_bytes()).hexdigest()
    args = ("property-report", "--store", store, "--app", app, "--lock", lock)
    call(*args, "0"*64, reject="conflict")
    call(*args, pin, reject="source_unavailable")
    assert not store.exists()
    expected = {
        2: (False, "changed", "650000000"),
        3: (True, "missing", "510000000"),
        5: (True, "sold_confirmed", "515000000"),
    }
    for i in range(1, 6):
        call("property-import", "--store", store, "--scan", fixtures / f"scan-{i}.json")
        if i not in expected:
            continue
        complete, event, price = expected[i]
        data = (store / "state.json").read_bytes()
        rendered = call(*args, pin)
        assert set(rendered)=={"schema","status","captured_at","complete","listings","events","app_lock_sha256","plan_sha256","html"}
        assert rendered["schema"]==1 and rendered["status"]=="rendered" and rendered["captured_at"]==i*100
        assert rendered["complete"] is complete and rendered["listings"]==2 and rendered["events"]==1
        assert rendered["app_lock_sha256"]==pin and len(rendered["plan_sha256"])==64
        html=rendered["html"]
        assert "Киров, квартира А" in html and "Киров, квартира Б" in html and "Студия «Север»" not in html
        assert event in html and price in html and "<img" not in html and "demo-photo-" not in html
        if i < 5: assert "sold_confirmed" not in html
        assert (store / "state.json").read_bytes()==data

print("Committed property report: current listings only, latest batch, exact prices, no preset fallback or state writes.")
