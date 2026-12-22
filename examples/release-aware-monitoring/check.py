"""Check a local release-vintage example with a fixed independent oracle."""
import json
from pathlib import Path
import subprocess
import sys
import tempfile


def require(condition, message):
    if not condition:
        raise SystemExit(message)


def main():
    require(len(sys.argv) == 2, "usage: check.py /absolute/path/to/atomloom")
    binary = Path(sys.argv[1]).resolve(strict=True)
    root = Path(__file__).resolve().parent
    with tempfile.TemporaryDirectory(prefix="atomloom-release-aware-check-") as scratch:
        def native(*args):
            return subprocess.run([binary, *args], cwd=scratch, stdin=subprocess.DEVNULL,
                                  capture_output=True, timeout=15, check=False)
        compiled = native("compile-text", root/"flow.loom")
        require(compiled.returncode == 0 and json.loads(compiled.stdout) ==
                json.loads((root/"flow.loom.json").read_bytes()), "Portable plan mismatch")
        for kind, name in (("run-text","flow.loom"),("run","flow.loom.json")):
            result = native(kind, root/name, "--input", root/"input.json")
            require(result.returncode == 0 and not result.stderr and json.loads(result.stdout) ==
                    json.loads((root/"expected.json").read_bytes()), "Release-aware oracle mismatch")
        source = json.loads((root/"input.json").read_bytes())
        source["revisions"].append({**source["revisions"][-1], "value":12345})
        bad = Path(scratch,"ambiguous.json")
        bad.write_text(json.dumps(source),encoding="utf-8")
        result=native("run",root/"flow.loom.json","--input",bad)
        require(result.returncode and not result.stdout and json.loads(result.stderr)["code"]=="conflict",
                "Ambiguous unselected release was not refused")
    print("Release-aware join: exact vintage, chronological eligibility and original decision order verified.")


if __name__ == "__main__":
    main()
