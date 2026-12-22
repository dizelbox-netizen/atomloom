"""Check the maintenance fixture with an independent day-by-day Python oracle."""
from datetime import date, timedelta
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory

HERE = Path(__file__).resolve().parent

def check(cli, work):
    sample = HERE / "input.json"
    flow = HERE / "flow.loom"
    inputs = json.loads(sample.read_bytes())
    d = date.fromisoformat(inputs["dtstart"])
    first = date.fromisoformat(inputs["window_start"])
    stop = date.fromisoformat(inputs["window_end"])
    monday = d - timedelta(days=d.weekday())
    rule = inputs["schedule"]
    planned = []
    index = 0
    while d < stop and index < rule["count"]:
        if (d - monday).days // 7 % rule["interval"] == 0 and d.isoweekday() in rule["weekdays"]:
            index += 1
            if d >= first and d.isoformat() not in inputs["exclude"]:
                planned.append({"date": d.isoformat(), "ordinal": index})
        d += timedelta(days=1)
    if planned != [{"date": "2025-01-06", "ordinal": 2}, {"date": "2025-01-10", "ordinal": 4},
                   {"date": "2025-01-20", "ordinal": 5}]:
        raise SystemExit("Unexpected independent calendar oracle")
    def ok(*args):
        r = subprocess.run([cli, *args], capture_output=True, timeout=10)
        if r.returncode or r.stderr:
            raise SystemExit("Unexpected native failure")
        return r.stdout
    raw = ok("run-text", flow, "--input", sample)
    if json.loads(raw) != {"count": len(planned), "planned_visits": planned}:
        raise SystemExit("Unexpected recurrence results")
    portable = work / "flow.json"
    portable.write_bytes(ok("compile-text", flow))
    if raw != ok("run", portable, "--input", sample):
        raise SystemExit("Unexpected text/portable difference")

if __name__ == "__main__":
    if len(sys.argv) != 2:
        raise SystemExit("usage: check.py /absolute/path/to/atomloom")
    with TemporaryDirectory(prefix="atomloom-local-maintenance-") as tmp:
        check(Path(sys.argv[1]).resolve(strict=True), Path(tmp))
    print("Offline maintenance dates: exact year boundary, holiday exclusion and finite original ordinals.")
