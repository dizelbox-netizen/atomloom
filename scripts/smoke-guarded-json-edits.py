"""Prove guarded nested JSON edits preserve unrelated values and fail atomically."""
import json
from pathlib import Path
import subprocess
import sys

cli, fixture, work = map(Path, sys.argv[1:])
original = json.loads((fixture / "input.json").read_bytes())
expected = json.loads((fixture / "expected.json").read_bytes())


def run(case, content):
    source = work / f"guarded-json-{case}.json"
    source.write_text(json.dumps(content), encoding="utf-8")
    return subprocess.run(
        [cli, "run", fixture / "flow.loom.json", "--input", source],
        capture_output=True, timeout=15,
    )


# The whole document may differ outside the edited paths, and that data survives.
original["patch_base"]["concurrent"] = "keep"
expected["updated"]["concurrent"] = "keep"
passed = run("unrelated", original)
if passed.returncode or passed.stderr or json.loads(passed.stdout) != expected:
    raise SystemExit("Guarded edit failed to preserve an unrelated concurrent field")

# An edited value differs by exactly 1 near the int64 boundary. Earlier
# edits must not leak in a partial success response.
original["patch_base"]["config"]["slash/key"]["x~y"] -= 1
rejected = run("stale", original)
if (rejected.returncode != 1 or rejected.stdout
        or json.loads(rejected.stderr).get("code") != "conflict"):
    raise SystemExit("Stale guarded edit was not rejected with no output")

print("Guarded JSON edits: preserved unrelated field, rejected stale leaf with no partial output.")
