"""Verify the local inventory formula against handwritten evidence expectations."""
import json
from pathlib import Path
import subprocess
import sys
import tempfile


HERE = Path(__file__).resolve().parent
REDACTED = "never-echo-fixture"
SEGMENT = "batch%2F7%20%23%3F%252F"


def require(ok, diagnostic):
    if not ok:
        raise SystemExit(diagnostic)


def verify(binary, scratch):
    source = HERE / "flow.loom"
    native = [binary, "run-text", source, "--input"]
    sample = json.loads((HERE / "input.json").read_bytes())
    expected = json.loads((HERE / "expected.json").read_bytes())

    def child(*args):
        return subprocess.run(args, cwd=scratch, stdin=subprocess.DEVNULL,
                              capture_output=True, timeout=15, check=False)

    def result(reply, answer):
        require(reply.returncode == 0 and not reply.stderr, "Native run failed")
        value = json.loads(reply.stdout)
        require(type(value.get("evidence_found")) is bool and value == answer,
                "Exact detached output disagrees with fixture")
        return reply.stdout

    require(expected == {"evidence_found": True, "path_segment": SEGMENT}, "Unexpected golden")
    raw = result(child(*native, HERE / "input.json"), expected)
    compiled = child(binary, "compile-text", source)
    require(compiled.returncode == 0 and not compiled.stderr, "Formula did not compile")
    portable = scratch / "compiled.json"
    portable.write_bytes(compiled.stdout)
    require(result(child(binary, "run", portable, "--input", HERE / "input.json"), expected) == raw,
            "Text and exact JSON results differ")

    modified = scratch / "case.json"

    def case(patch, found):
        modified.write_text(json.dumps({**sample, **patch}), encoding="utf-8")
        result(child(*native, modified), {"evidence_found": found, "path_segment": SEGMENT})

    # Alternate's two fields occur across two records, but never together.
    case({"use_expected": False}, False)
    case({"expected": {"sequence": "9007199254740993", "state": "released"}}, True)
    case({"expected": {"sequence": "9007199254740993", "state": "ready"}}, False)
    # A missing note on the text-identity row is not explicit null.
    case({"expected": {"sequence": "9007199254740993", "note": None}}, False)
    case({"expected": {"sequence": 9007199254740993, "note": None}}, True)

    for patch in ({"expected": {}}, {"item_segment": REDACTED + "\n"}):
        modified.write_text(json.dumps({**sample, **patch,
                             "captured": [{**sample["captured"][0], "internal": REDACTED}]}),
                            encoding="utf-8")
        rejected = child(*native, modified)
        require(rejected.returncode == 1 and not rejected.stdout
                and REDACTED.encode() not in rejected.stderr
                and json.loads(rejected.stderr).get("code") == "invalid_input",
                "Invalid request produced output or exposed captured content")


if __name__ == "__main__":
    require(len(sys.argv) == 2, "usage: check.py /absolute/path/to/trusted/atomloom")
    tool = Path(sys.argv[1]).resolve(strict=True)
    with tempfile.TemporaryDirectory(prefix="atomloom-inventory-evidence-") as directory:
        verify(tool, Path(directory))
    print("Inventory evidence: exact typed conjunction, null/absent, segment encoding and safe refusals verified.")
