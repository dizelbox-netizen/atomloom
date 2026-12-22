"""Check the native JSONL CLI through OS pipes without a provider or listener."""
import json
from pathlib import Path
import subprocess
import sys

ROOT = Path(__file__).resolve().parent
BIN = Path(sys.argv[1]).resolve(strict=True)
PIN = "928b18892e7829dd5adb16e88492e62bc9c0057d4f8e8d4054dae5c3967401ad"
ARGS = [BIN, "run-jsonl", ROOT / "flow.loom.json", "--expect-plan", PIN, "--max-records", "2"]
EXACT = (ROOT / "expected.jsonl").read_bytes()


def run(args, stdin, error=None):
    result = subprocess.run(args, input=stdin, capture_output=True, timeout=15)
    if error:
        assert result.returncode and json.loads(result.stderr)["code"] == error
        assert b'"complete"' not in result.stdout and b"private-value" not in result.stderr
    else:
        assert not result.returncode and not result.stderr
    return result.stdout


assert run(ARGS, (ROOT / "input.jsonl").read_bytes()) == EXACT
assert run(ARGS, b"") == b'{"records":0,"type":"complete"}\n'
assert run(ARGS, b'{"n":1}\n{"n":"private-value"}\n{"n":9}\n', "invalid_input") == (
    b'{"index":0,"outputs":{"reading":1},"type":"record"}\n'
)
assert run(ARGS, b'{"n":1}\n{"n":2}\n{"n":3}\n', "limit").count(b'\n') == 2
bad = [*ARGS]
bad[4] = "0" * 64
assert not run(bad, b'not even JSON', "conflict")
print("Native JSONL pipes: exact signed values and explicit completion; provisional failures never complete.")
