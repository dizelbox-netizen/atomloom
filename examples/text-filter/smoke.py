"""Compare a pure FILTER bundle under the real CLI text and JSON paths."""
import json
from pathlib import Path
import subprocess
import sys

if len(sys.argv) != 2:
    raise SystemExit("usage: smoke.py TRUSTED_ATOMLOOM_BINARY")
cli = Path(sys.argv[1]).resolve(strict=True)
here = Path(__file__).resolve().parent
golden = json.loads((here / "expected.json").read_bytes())


def run(*args):
    return subprocess.run([cli, *args], stdin=subprocess.DEVNULL,
                          capture_output=True, timeout=20)


for command, source in (("run-text", "flow.loom"), ("run", "flow.loom.json")):
    result = run(command, here / source, "--input", here / "input.json")
    if result.returncode or result.stderr:
        raise SystemExit("FILTER CLI evaluation failed")
    got = json.loads(result.stdout)
    if got != golden or not all(type(row["count"]) is int for row in got["kept"]):
        raise SystemExit("FILTER lost order, duplicate rows or an exact int64")
print("FILTER text and portable JSON: exact signed boundaries, original order and duplicate records.")
