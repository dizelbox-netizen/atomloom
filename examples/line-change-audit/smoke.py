"""Native CLI checks lossless line audit reconstruction and its bounded matrix."""
import json
from pathlib import Path
import subprocess
import sys
import tempfile

cli = Path(sys.argv[1]).resolve(strict=True)
here = Path(__file__).resolve().parent
source = json.loads((here / "input.json").read_bytes())
golden = json.loads((here / "expected.json").read_bytes())

with tempfile.TemporaryDirectory(prefix="atomloom-line-audit-") as work:
    inputs = Path(work) / "input.json"

    def run(data, error=None):
        inputs.write_text(json.dumps(data), encoding="utf-8")
        out = subprocess.run([cli, "run", here / "flow.loom.json", "--input", inputs],
                             capture_output=True, timeout=15)
        if error:
            assert out.returncode == 1 and not out.stdout
            assert json.loads(out.stderr)["code"] == error
            return
        assert out.returncode == 0 and not out.stderr
        return json.loads(out.stdout)

    actual = run(source)
    assert actual == golden
    for side, kinds in (("before", {"equal", "remove"}), ("after", {"equal", "add"})):
        assert "".join(r["text"] for r in actual["changes"] if r["kind"] in kinds) == source[side]
    assert run({"before": "", "after": ""}) == {"changes": []}
    run({"before":"A\n" * 1024, "after":"B\n" * 1024}, error="limit")

print("Line audit: exact both-source reconstruction, CRLF/final newline preserved, bounded matrix rejection.")
