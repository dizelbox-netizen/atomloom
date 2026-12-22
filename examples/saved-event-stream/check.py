"""Check saved SSE parsing through the ordinary local CLI in both formats."""
import json
from pathlib import Path
import subprocess
import sys
import tempfile


ROOT = Path(__file__).resolve().parent
ATOMLOOM = Path(sys.argv[1]).resolve()


def run(*args, invalid=False):
    completed = subprocess.run([ATOMLOOM, *args], capture_output=True, timeout=10, check=False)
    if invalid:
        assert completed.returncode != 0 and completed.stdout == b"", completed
        error = json.loads(completed.stderr)
        assert error["code"] in {"invalid_input", "limit"}, error
        assert b"staged-not-for-diagnostics" not in completed.stderr, error
        return
    assert completed.returncode == 0 and not completed.stderr, completed
    return completed.stdout


flow = ROOT / "flow.loom"
portable = ROOT / "flow.loom.json"
sample = ROOT / "input.json"
assert run("compile-text", flow) == portable.read_bytes()
expected = json.loads((ROOT / "expected.json").read_bytes())
assert len(expected["events"]) == 4 and expected["selected_count"] == 1
got = run("run-text", flow, "--input", sample)
assert got == run("run", portable, "--input", sample)
assert json.loads(got) == expected
with tempfile.TemporaryDirectory(prefix="atomloom-saved-sse-") as temp:
    bad = Path(temp) / "bad.json"
    for transcript in (
        "data: complete\n\n:" + "x" * 65536 + "staged-not-for-diagnostics",
        "data\n\n" * 1025,
    ):
        bad.write_text(json.dumps({"transcript": transcript, "selected_type": "message"}))
        run("run-text", flow, "--input", bad, invalid=True)
        run("run", portable, "--input", bad, invalid=True)
    bad.write_bytes(b'{"transcript":"data: \xff\\n\\n","selected_type":"message"}')
    run("run-text", flow, "--input", bad, invalid=True)
print("Saved SSE: four complete events, partial EOF discarded, filters applied, text and portable JSON agree.")
