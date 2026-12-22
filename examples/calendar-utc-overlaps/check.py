"""Check an editable composed bundle against a separate UTC interval oracle."""
from datetime import datetime, timezone
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory

home = Path(__file__).resolve().parent
binary = Path(sys.argv[1]).resolve(strict=True)
source = home / "flow.loom"
left = [("nested", "20280301T000200Z", "20280301T000400Z"),
        ("wide", "20280229T235900Z", "20280301T000500Z")]
right = [("adjacent", "20280301T000500Z", "20280301T000600Z"),
         ("bridge", "20280301T000100Z", "20280301T000300Z")]


def ics(rows, day=None):
    lines = ["BEGIN:VCALENDAR", "VERSION:2.0", "PRODID:-//AtomLoom//UTC proof//EN"]
    for uid, start, end in rows:
        lines.extend(["BEGIN:VEVENT", "UID:" + uid, "DTSTAMP:20261220T123456Z",
                      "DTSTART:" + start, "DTEND:" + end, "END:VEVENT"])
    if day:
        lines.extend(["BEGIN:VEVENT", "UID:" + day, "DTSTAMP:20261220T123456Z",
                      "DTSTART;VALUE=DATE:20280229", "DTEND;VALUE=DATE:20280301", "END:VEVENT"])
    return "\r\n".join(lines + ["END:VCALENDAR", ""])


def timestamp(s):
    return datetime.strptime(s, "%Y%m%dT%H%M%SZ").replace(tzinfo=timezone.utc)


def iso(s):
    return timestamp(s).isoformat().replace("+00:00", "Z")


def records(rows):
    return [{"id": uid, "start": iso(start), "end": iso(end)} for uid, start, end in rows]


overlaps = []
for lid, lstart, lend in sorted(left, key=lambda row: row[1]):
    for rid, rstart, rend in sorted(right, key=lambda row: row[1]):
        start = max(timestamp(lstart), timestamp(rstart))
        end = min(timestamp(lend), timestamp(rend))
        if start < end:
            overlaps.append(dict(left_id=lid, right_id=rid, start=int(start.timestamp()),
                                 end=int(end.timestamp()), duration=int((end - start).total_seconds())))
assert [(x["left_id"], x["right_id"], x["duration"]) for x in overlaps] == [
    ("wide", "bridge", 120), ("nested", "bridge", 60)]
expected = dict(overlaps_unix_seconds=overlaps, left_utc_source=records(left), right_utc_source=records(right),
                excluded_left_all_day=1, excluded_right_all_day=0)
sample = dict(left_ics=ics(left, "floating-day"), right_ics=ics(right))

assert json.loads((home / "input.json").read_bytes()) == sample
assert json.loads((home / "expected.json").read_bytes()) == expected

with TemporaryDirectory(prefix="atomloom-calendar-utc-overlaps-") as directory:
    root = Path(directory)
    portable = root / "bundle.json"
    inputs = root / "input.json"
    portable.write_bytes(subprocess.check_output([binary, "compile-text", source], timeout=20))
    inputs.write_text(json.dumps(sample), encoding="utf-8")
    observed = subprocess.check_output([binary, "run-text", source, "--input", inputs], timeout=20)
    assert observed == subprocess.check_output([binary, "run", portable, "--input", inputs], timeout=20)
    assert json.loads(observed) == expected, observed
    rejected = dict(sample, left_ics=sample["left_ics"].replace("UID:nested", "UID:wide", 1))
    inputs.write_text(json.dumps(rejected), encoding="utf-8")
    result = subprocess.run([binary, "run-text", source, "--input", inputs], capture_output=True, timeout=20)
    assert result.returncode == 1 and not result.stdout and json.loads(result.stderr)["node"] == "left_all", result

print("Local UTC calendar conflicts: exact independent 120s/60s pairs, adjacent excluded, civil day counted separately.")
