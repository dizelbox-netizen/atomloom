"""Verify the authored formula and its compiled counterpart against both goldens."""
import json
from pathlib import Path
import subprocess
import sys
import tempfile


def main():
    if len(sys.argv) != 2:
        raise SystemExit("usage: check.py TRUSTED_ATOMLOOM")
    binary = Path(sys.argv[1]).resolve(strict=True)
    here = Path(__file__).resolve().parent
    source = here / "flow.loom"

    def run(*args):
        reply = subprocess.run(
            [binary, *args], stdin=subprocess.DEVNULL, capture_output=True,
            timeout=15, check=False,
        )
        if reply.returncode or reply.stderr:
            raise SystemExit(f"CLI failed: {args[0]}")
        return reply.stdout

    with tempfile.TemporaryDirectory(prefix="atomloom-records-three-way-") as tmp:
        portable = Path(tmp) / "formula.json"
        portable.write_bytes(run("compile-text", source))
        for suffix in ("", "-conflict"):
            fixture = here / ("conflict.json" if suffix else "input.json")
            expected = json.loads((here / f"expected{suffix}.json").read_bytes())
            authored = run("run-text", source, "--input", fixture)
            if authored != run("run", portable, "--input", fixture) or json.loads(authored) != expected:
                raise SystemExit(f"unexpected review result for {fixture.name}")
    print("Three-way records: exact clean merge and conflict-only report.")


if __name__ == "__main__":
    main()
