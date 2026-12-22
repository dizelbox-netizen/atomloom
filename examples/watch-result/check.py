"""Verify a fresh stock WATCH receipt without replaying or mutating its state."""
from pathlib import Path
import fcntl
import json
import subprocess
import sys
import tempfile

cli = Path(sys.argv[1]).resolve(strict=True)
source = Path(__file__).resolve().parents[1] / "scheduled-counter" / "flow.loom.json"


def invoke(*args, error=None):
    result = subprocess.run([cli, *args], capture_output=True, timeout=15)
    if error is not None:
        assert result.returncode == 1 and not result.stdout, result.returncode
        assert json.loads(result.stderr)["code"] == error
        assert b"synthetic-private" not in result.stderr
        return
    assert result.returncode == 0 and not result.stderr, result.stderr
    return json.loads(result.stdout)


def fingerprint(directory):
    return {p.name: (p.read_bytes(), p.stat().st_mtime_ns) for p in directory.iterdir()}


with tempfile.TemporaryDirectory(prefix="watch-receipt-") as scratch:
    root = Path(scratch)
    state = root / "state"
    initial = root / "initial.json"
    initial.write_text('{"count":9223372036854775806,"note":"synthetic-private"}')
    config = source.with_name("config.json")
    plan = invoke("contract", source)["plan_hash"]
    args = ["watch", source, "--state-dir", state, "--every", "720h", "--initial", initial, "--config", config]
    invoke(*args, "--result", "--expect-plan", "0" * 64, "--expect-slot", "0", "--expect-tick", "1", error="invalid_version")
    assert not state.exists()
    commit = invoke(*args, "--once", "--expect-plan", plan)
    assert commit["ran"] and commit["record"]["ticks"] == 1
    slot = commit["record"]["last_slot"]
    del commit
    snapshot = fingerprint(state)
    receipt = ["--expect-plan", plan, "--result", "--expect-slot", str(slot), "--expect-tick", "1"]
    with (state / "store.lock").open("rb") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        for _ in range(2):
            assert invoke(*args, *receipt) == {"slot": slot, "tick": 1, "result": 9223372036854775807}
        invoke(*args, *receipt[:-1], "2", error="conflict")
        invoke(*args, *receipt, "--once", error="invalid_input")
        invoke(*args, *receipt, "--status", error="invalid_input")
        invoke(*args, *receipt, "--as-of", str(slot), error="invalid_input")
        invoke(*args, *receipt, "--addr", "127.0.0.1:0", error="invalid_input")
        altered = root / "altered.json"
        altered.write_text('{"count":9223372036854775806}')
        changed = [altered if x == initial else x for x in args]
        invoke(*changed, *receipt, error="conflict")
    assert fingerprint(state) == snapshot
print("WATCH: fresh lock-free reads returned exactly the pinned signed result, without rerun or state changes")
