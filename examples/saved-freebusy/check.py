"""Verify the public synthetic busy-period sample without connected calendars."""
from datetime import datetime, timezone
import json
from pathlib import Path
import subprocess
import sys
import tempfile

HERE = Path(__file__).resolve().parent
CLI = Path(sys.argv[1]).resolve(strict=True)
FLOW = HERE / "flow.loom"


def call(*args, error=None):
    proc = subprocess.run([CLI, *args], capture_output=True, timeout=10)
    if error:
        assert proc.returncode and not proc.stdout
        assert json.loads(proc.stderr)["code"] == error
        assert b"not-for-output@example.test" not in proc.stderr
        return
    assert proc.returncode == 0 and not proc.stderr, proc.stderr
    return proc.stdout


def epoch(hour, minute):
    return int(datetime(2026, 2, 2, hour, minute, tzinfo=timezone.utc).timestamp())


with tempfile.TemporaryDirectory(prefix="atomloom-saved-freebusy-") as temp:
    tmp = Path(temp)
    portable, inputs = tmp/"flow.json", tmp/"input.json"
    portable.write_bytes(call("compile-text", FLOW))
    assert json.loads(call("contract-text", FLOW)) == json.loads(call("contract", portable))

    def both(text, error=None):
        inputs.write_text(json.dumps({"text":text}),encoding="utf-8")
        a = call("run-text", FLOW, "--input", inputs, error=error)
        b = call("run", portable, "--input", inputs, error=error)
        assert a == b
        return None if error else json.loads(a)

    captured = json.loads((HERE/"input.json").read_bytes())["text"]
    got = both(captured)
    assert got == json.loads((HERE/"expected.json").read_bytes())
    assert got["counts_by_kind"] == {"busy":2,"busy_tentative":1,"busy_unavailable":1}
    assert got["declared_intervals"] == [
        {"start":epoch(*start),"end":epoch(*end),"kind":kind} for start,end,kind in [
            ((9,0),(9,30),"busy"), ((14,0),(15,0),"busy"),
            ((11,0),(11,30),"busy_tentative"), ((16,30),(17,0),"busy_unavailable"),
        ]
    ]
    both(captured.replace("FREEBUSY;FBTYPE=BUSY-TENTATIVE:","FREEBUSY;FBTYPE=FREE:"), "invalid_input")
    both(captured.replace("END:VFREEBUSY","CONTACT:mailto:not-for-output@example.test\r\nEND:VFREEBUSY"), "invalid_input")
    both(captured.replace("DTEND:20260202T180000Z","DTEND:20260202T164500Z"), "invalid_input")
print("Saved VFREEBUSY: four ordered UTC records and exact types in both CLI formats; no calendar access.")
