"""Verify the sample bytes, or explicitly export the stock local formula output."""
from datetime import date, timedelta
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory

HERE = Path(__file__).resolve().parent

def native(cli, *args):
    return subprocess.run([cli, *args], capture_output=True, timeout=10)

def ok(result):
    if result.returncode or result.stderr:
        raise SystemExit("Native editable calendar export failed")
    return result.stdout

def run(cli, source):
    return ok(native(cli, "run-text", HERE / "flow.loom", "--input", source))

def check(cli, work):
    sample = HERE / "input.json"
    raw = run(cli, sample)
    data = json.loads(raw)
    lines = ["BEGIN:VCALENDAR", "VERSION:2.0", "PRODID:-//AtomLoom//Local Calendar//EN"]
    seen = set()
    for day in ("2025-01-06", "2025-01-10", "2025-01-20"):
        d = date.fromisoformat(day)
        uid = "workshop-filter-01@" + day
        if uid in seen:
            raise SystemExit("Duplicate independent event UID")
        seen.add(uid)
        lines += ["BEGIN:VEVENT", "UID:" + uid, "DTSTAMP:20241226T101500Z",
                  "DTSTART;VALUE=DATE:" + d.strftime("%Y%m%d"),
                  "DTEND;VALUE=DATE:" + (d + timedelta(days=1)).strftime("%Y%m%d"),
                  r"SUMMARY:Inspect filter\, record condition", "END:VEVENT"]
    expected = "\r\n".join([*lines, "END:VCALENDAR", ""])
    if data != {"count": 3, "ics": expected} or b"20250108" in data["ics"].encode("utf-8"):
        raise SystemExit("Exact UTF-8 calendar bytes differ")
    bundle = work / "flow.json"
    bundle.write_bytes(ok(native(cli, "compile-text", HERE / "flow.loom")))
    if raw != ok(native(cli, "run", bundle, "--input", sample)):
        raise SystemExit("Portable and text output differ")
    fixture = json.loads(sample.read_bytes())
    bad = work / "bad.json"
    for changes in ({"series": "ops@x"}, {"dtstamp": "2024-12-26T10:15:00+01:00"}):
        bad.write_text(json.dumps({**fixture, **changes}), encoding="utf-8")
        failed = native(cli, "run-text", HERE / "flow.loom", "--input", bad)
        if failed.returncode != 1 or failed.stdout:
            raise SystemExit("Expected calendar refusal without output")

if __name__ == "__main__":
    if not (len(sys.argv) == 2 or len(sys.argv) == 4 and sys.argv[2] == "--export"):
        raise SystemExit("usage: check.py /absolute/path/to/atomloom [--export INPUT.json]")
    tool = Path(sys.argv[1]).resolve(strict=True)
    if len(sys.argv) == 4:
        payload = json.loads(run(tool, Path(sys.argv[3]).resolve(strict=True)))
        sys.stdout.buffer.write(payload["ics"].encode("utf-8"))
    else:
        with TemporaryDirectory(prefix="atomloom-calendar-export-") as tmp:
            check(tool, Path(tmp))
        print("Offline ICS: exact CRLF bytes, original recurrence order and holiday exclusion.")
