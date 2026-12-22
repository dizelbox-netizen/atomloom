"""Check event identity at the fixture boundary, then run native event sessions."""
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory

SUBJECT = Path(__file__).resolve().parents[1] / "event-sessions" / "flow.loom.json"

# Trusted synthetic events are keyed by (stream, event ID). The formula sees
# only ticks; it cannot tell a reused event from an independent one.
EVENTS = {
    **{("A", f"A{i}"): tick for i, tick in enumerate((0, 3, 10, 11, 15, 16, 25), 1)},
    **{("B", f"B{i}"): tick for i, tick in enumerate((0, 3, 10), 1)},
}
CASES = (
    ("calibration", "A", ("A1", "A2", "A3"), "calibration",
     [(0, 3, 2), (10, 10, 1)], [(3, 10, 7)]),
    ("overlap", "A", ("A2", "A3", "A4"), "replay",
     [(3, 3, 1), (10, 11, 2)], [(3, 10, 7)]),
    ("later_same_stream", "A", ("A5", "A6", "A7"), "fresh",
     [(15, 16, 2), (25, 25, 1)], [(16, 25, 9)]),
    ("equal_ticks_other_stream", "B", ("B1", "B2", "B3"), "fresh",
     [(0, 3, 2), (10, 10, 1)], [(3, 10, 7)]),
)


def evaluate(binary):
    calibration = set()
    with TemporaryDirectory(prefix="atomloom-event-identity-") as temp:
        for name, stream, ids, expected_route, sessions, gaps in CASES:
            keys = [(stream, event_id) for event_id in ids]
            if len(set(keys)) != len(keys):
                raise ValueError("duplicate event identity within window")
            if name == "calibration":
                calibration.update(keys)
                route = "calibration"
            else:
                route = "replay" if calibration.intersection(keys) else "fresh"
            if route != expected_route:
                raise ValueError(f"wrong route for {name}")

            ticks = [EVENTS[key] for key in keys]
            datum = Path(temp) / "input.json"
            datum.write_text(json.dumps({"ticks": ticks, "max_gap": 3}))
            run = subprocess.run([binary, "run", SUBJECT, "--input", datum],
                                 capture_output=True, check=True, timeout=20)
            if run.stderr:
                raise ValueError(f"unexpected native diagnostic for {name}")
            expected = {
                "sessions": [dict(first=a, last=b, count=n) for a, b, n in sessions],
                "gaps": [dict(after=a, before=b, gap=n) for a, b, n in gaps],
            }
            if json.loads(run.stdout) != expected:
                raise ValueError(f"wrong native results for {name}")
            print(f"{name}: {route}, {len(sessions)} sessions, {len(gaps)} long gaps")


if __name__ == "__main__":
    if len(sys.argv) != 2:
        raise SystemExit("usage: python3 check.py /path/to/atomloom")
    evaluate(Path(sys.argv[1]).resolve())
