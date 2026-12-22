"""Compare two independent authored calendar snapshots without using a live calendar."""
from datetime import date, datetime, timezone
import json
from pathlib import Path
import subprocess
import sys
import tempfile

here = Path(__file__).resolve().parent
binary = Path(sys.argv[1]).resolve(strict=True)
flow = here / "flow.loom"

old_lines = [
    "BEGIN:VCALENDAR", "VERSION:2.0", "PRODID:-//AtomLoom//Local proof//EN",
    "BEGIN:VEVENT", "UID:training", "DTSTAMP:20260201T110000Z",
    "DTSTART:20280418T235900Z", "DTEND:20280419T000100Z",
    r"SUMMARY:Тренировка\, часть",
    "  1", "END:VEVENT",
    "BEGIN:VEVENT", "UID:leap-review", "DTSTAMP:20260201T110000Z",
    "DTSTART;VALUE=DATE:20280229", "DTEND;VALUE=DATE:20280301",
    "SUMMARY:Проверка", "END:VEVENT",
    "END:VCALENDAR", "",
]
new_lines = [
    "BEGIN:VCALENDAR", "VERSION:2.0", "PRODID:-//AtomLoom//Local proof//EN",
    "BEGIN:VEVENT", "UID:walk", "DTSTAMP:20260202T120000Z",
    "DTSTART;VALUE=DATE:20280420", "DTEND;VALUE=DATE:20280421",
    "SUMMARY:Прогулка", "END:VEVENT",
    "BEGIN:VEVENT", "UID:training", "DTSTAMP:20260202T120000Z",
    "DTSTART:20280419T000000Z", "DTEND:20280419T000200Z",
    r"SUMMARY:Тренировка\, часть 1", "END:VEVENT",
    "END:VCALENDAR", "",
]


def utc(y, m, d, h, minute):
    return datetime(y, m, d, h, minute, tzinfo=timezone.utc).isoformat().replace("+00:00", "Z")


def event(uid, kind, start, end, summary):
    return dict(uid=uid, kind=kind, start=start, end=end, summary=summary)


leap = event("leap-review", "all_day", date(2028, 2, 29).isoformat(), date(2028, 3, 1).isoformat(), "Проверка")
old_time = event("training", "utc", utc(2028, 4, 18, 23, 59), utc(2028, 4, 19, 0, 1), "Тренировка, часть 1")
new_time = event("training", "utc", utc(2028, 4, 19, 0, 0), utc(2028, 4, 19, 0, 2), "Тренировка, часть 1")
walk = event("walk", "all_day", date(2028, 4, 20).isoformat(), date(2028, 4, 21).isoformat(), "Прогулка")
expected = {"changes": [
    {"id": "walk", "before": None, "after": walk},
    {"id": "training", "before": old_time, "after": new_time},
    {"id": "leap-review", "before": leap, "after": None},
]}

data = {"before_ics": "\r\n".join(old_lines), "after_ics": "\n".join(new_lines)}


with tempfile.TemporaryDirectory(prefix="atomloom-calendar-compare-") as work:
    root = Path(work)
    inputs, portable = root / "inputs.json", root / "flow.json"
    portable.write_bytes(subprocess.check_output([binary, "compile-text", flow], timeout=15))
    commands = ([binary, "run-text", flow, "--input", inputs], [binary, "run", portable, "--input", inputs])

    def check(input_data, expected_output=None):
        inputs.write_text(json.dumps(input_data, ensure_ascii=False), encoding="utf-8")
        results = [subprocess.run(cmd, capture_output=True, timeout=15) for cmd in commands]
        if expected_output is not None:
            assert all(x.returncode == 0 and not x.stderr for x in results), results
            assert results[0].stdout == results[1].stdout
            assert json.loads(results[0].stdout) == expected_output
        else:
            assert all(x.returncode == 1 and not x.stdout for x in results), results
            assert all(json.loads(x.stderr)["node"] == "after" for x in results), results

    check(data, expected)
    check(dict(data, after_ics=data["after_ics"].replace("UID:walk\n", "UID:walk\nRRULE:FREQ=DAILY\n", 1)))
    check(dict(data, after_ics=data["after_ics"].replace("UID:walk\n", "UID:training\n", 1)))
    check(dict(data, after_ics=data["after_ics"].replace("DTEND;VALUE=DATE:20280421", "DTEND:20280421T000000Z", 1)))

print("Calendar snapshots: 3 exact changes, UTC and civil bounds preserved, recurrence/duplicate/mixed time rejected.")
