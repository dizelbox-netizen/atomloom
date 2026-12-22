"""Inspect actual bounded calendar text bytes with an independent text oracle."""
import json
import subprocess
import sys
from pathlib import Path
from tempfile import TemporaryDirectory

here = Path(__file__).resolve().parent
binary = Path(sys.argv[1]).resolve(strict=True)
source = here / "flow.loom"
date_text = "Учебный макет; " + "Блок 🧩 " * 18 + "\nПроверка, этап \\ два"
normal = {"events": [
    {"uid": "day-7", "kind": "all_day", "start": "2028-02-29", "end": "2028-03-01", "summary": ""},
    {"uid": "timed-8", "kind": "utc", "start": "2028-04-18T23:59:00Z", "end": "2028-04-19T00:02:00Z",
     "summary": date_text},
], "dtstamp": "2026-12-20T12:34:56Z"}


def independent(raw):
    assert raw.endswith(b"\r\n")
    residual = raw.replace(b"\r\n", b"")
    assert b"\r" not in residual and b"\n" not in residual
    physical = raw[:-2].split(b"\r\n")
    assert all(0 < len(line) <= 75 for line in physical)
    assert sum(line.startswith(b" ") for line in physical) >= 2
    lines = []
    for piece in physical:
        s = piece.decode("utf-8")
        if s.startswith(" "):
            assert lines and len(s) > 1
            lines[-1] += s[1:]
        else:
            lines.append(s)
    assert sum(n == "BEGIN:VEVENT" for n in lines) == sum(n == "END:VEVENT" for n in lines) == 2
    assert lines.count("DTSTAMP:20261220T123456Z") == 2
    assert "DTSTART;VALUE=DATE:20280229" in lines and "DTEND;VALUE=DATE:20280301" in lines
    assert "DTSTART:20280418T235900Z" in lines and "DTEND:20280419T000200Z" in lines
    expected_summary = r"SUMMARY:Учебный макет\; " + "Блок 🧩 " * 18 + r"\nПроверка\, этап \\ два"
    assert expected_summary in lines and "SUMMARY:" in lines
    assert not any(x.startswith(("METHOD:", "ATTENDEE:", "BEGIN:VALARM")) for x in lines)


with TemporaryDirectory(prefix="atomloom-calendar-export-") as work:
    root = Path(work)
    portable, inputs = root / "flow.json", root / "input.json"
    portable.write_bytes(subprocess.check_output([binary, "compile-text", source], timeout=15))
    commands = ([binary, "run-text", source, "--input", inputs], [binary, "run", portable, "--input", inputs])

    def check(data, *, rejected=False):
        inputs.write_text(json.dumps(data, ensure_ascii=False), encoding="utf-8")
        outputs = [subprocess.run(cmd, capture_output=True, timeout=15) for cmd in commands]
        if rejected:
            assert all(o.returncode == 1 and not o.stdout for o in outputs), outputs
            assert all(json.loads(o.stderr)["node"] == "export" for o in outputs), outputs
            return None
        assert all(o.returncode == 0 and not o.stderr for o in outputs), outputs
        assert outputs[0].stdout == outputs[1].stdout
        answer = json.loads(outputs[0].stdout)
        assert answer["events"] == data["events"], answer
        return answer["text"].encode("utf-8")

    assert json.loads((here / "input.json").read_bytes()) == normal
    raw = check(normal)
    independent(raw)
    assert check(normal) == raw
    check(dict(normal, dtstamp="2026-12-20T15:34:56+03:00"), rejected=True)
    check(dict(normal, events=normal["events"] + normal["events"][:1]), rejected=True)
    invalid = dict(normal["events"][0], summary="not an embedded\r\nATTENDEE:other")
    check(dict(normal, events=[invalid]), rejected=True)

print("Calendar export: deterministic folded UTF-8 bytes, explicit UTC stamp and exact readback.")
