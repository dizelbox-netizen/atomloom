"""Run a pinned pure scheduled slot in independent local CLI invocations."""
import json
from pathlib import Path
import subprocess
import sys
import tempfile

binary = Path(sys.argv[1]).resolve(strict=True)
here = Path(__file__).resolve().parent
authored = here / "bundle.loom"


def run(*args):
    return subprocess.run([binary, *args], stdin=subprocess.DEVNULL, capture_output=True, timeout=15)


def ok(*args):
    reply = run(*args)
    assert reply.returncode == 0 and not reply.stderr, reply.stderr
    return json.loads(reply.stdout)


with tempfile.TemporaryDirectory(prefix="atomloom-watch-pin-") as scratch:
    root = Path(scratch)
    state = root / "state"
    portable = root / "bundle.json"
    portable.write_text(json.dumps(ok("compile-text", authored)), encoding="utf-8")
    pin = ok("contract-text", authored)["plan_hash"]
    assert ok("contract", portable)["plan_hash"] == pin
    args = ["--state-dir", state, "--every", "24h", "--initial", here / "initial.json", "--config", here / "config.json"]
    refusal = run("watch", authored, "--once", "--expect-plan", "0" * 64, *args)
    assert refusal.returncode == 1 and not refusal.stdout and not state.exists()
    assert json.loads(refusal.stderr)["code"] == "invalid_version"
    first = ok("watch", authored, "--once", "--expect-plan", pin, *args)
    assert first["ran"] is True and first["record"]["last_result"] == 1
    snapshot = (state / "state.json").read_bytes()
    assert ok("watch", portable, "--status", "--expect-plan", pin, *args) == first["record"]
    assert ok("watch", portable, "--once", "--expect-plan", pin, *args) == {"ran": False, "record": first["record"]}
    assert (state / "state.json").read_bytes() == snapshot
print("Pinned schedule: wrong plan did not create state; text and JSON share one committed slot.")
