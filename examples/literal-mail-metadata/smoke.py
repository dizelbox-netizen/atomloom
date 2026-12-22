"""Offline synthetic message metadata proof through the built CLI."""
import json
from pathlib import Path
import subprocess
import sys
import tempfile

cli = Path(sys.argv[1]).resolve(strict=True)
here = Path(__file__).resolve().parent
data = json.loads((here / "input.json").read_bytes())
golden = json.loads((here / "expected.json").read_bytes())
with tempfile.TemporaryDirectory(prefix="atomloom-mail-metadata-") as root:
    inputs = Path(root) / "input.json"

    def run(value, error=None):
        inputs.write_text(json.dumps(value), encoding="utf-8")
        proc = subprocess.run([cli, "run", here / "flow.loom.json", "--input", inputs],
                              capture_output=True, timeout=15)
        if error:
            assert proc.returncode == 1 and not proc.stdout
            assert json.loads(proc.stderr)["code"] == error
            return
        assert proc.returncode == 0 and not proc.stderr
        return json.loads(proc.stdout)

    assert run(data) == golden
    header = data["message"].split("\r\n\r\n", 1)[0]
    # Body syntax has no influence on the headers or declared media type.
    assert run(dict(data, message=header + "\r\n\r\nSubject: fake\rContent-Type: fake")) == golden
    run(dict(data, names=["from"]), error="invalid_input")
    run(dict(data, message=header.replace("\r\n", "\n", 1) + "\r\n\r\n"), error="invalid_input")
    run(dict(data, message=header + "\r\nContent-Type: text/html\r\n\r\n"), error="conflict")

print("Mail metadata: selected folded headers only; body unchanged when malformed; address request and duplicate type rejected.")
