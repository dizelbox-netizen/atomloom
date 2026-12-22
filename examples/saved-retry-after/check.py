"""Check both normal CLI formats for saved Retry-After observations."""
import json
from pathlib import Path
from subprocess import run
import sys
from tempfile import TemporaryDirectory

HERE = Path(__file__).resolve().parent
CLI = Path(sys.argv[1]).resolve(strict=True)
SOURCE = HERE / "flow.loom"


def call(*args, error=None):
    proc = run([CLI, *args], capture_output=True, timeout=10)
    if error:
        assert proc.returncode != 0 and not proc.stdout
        assert json.loads(proc.stderr)["code"] == error
        assert b"not-for-diagnostics" not in proc.stderr
        return
    assert proc.returncode == 0 and not proc.stderr, proc.stderr
    return proc.stdout


with TemporaryDirectory(prefix="atomloom-saved-retry-after-") as temporary:
    portable = Path(temporary) / "flow.json"
    portable.write_bytes(call("compile-text", SOURCE))
    inputs = Path(temporary) / "input.json"

    def both(data, error=None):
        inputs.write_text(json.dumps(data), encoding="utf-8")
        a = call("run-text", SOURCE, "--input", inputs, error=error)
        b = call("run", portable, "--input", inputs, error=error)
        assert a == b
        return None if error else json.loads(a)

    sample = json.loads((HERE / "input.json").read_bytes())
    assert both(sample) == json.loads((HERE / "expected.json").read_bytes())
    assert both({**sample, "captured_unix": (1 << 63) - 1})["source_b"]["delay_seconds"] == 0
    assert both({**sample, "a_fields": ["9223372036854775807"]})["source_a"]["delay_seconds"] == (1 << 63) - 1
    for fields in ([], ["1", "1"], ["1, 2"], ["not-for-diagnostics"]):
        both({**sample, "b_fields": fields}, "invalid_input")
    both({**sample, "captured_unix": -(1 << 63)}, "limit")
    both({**sample, "a_fields": ["9223372036854775808"]}, "limit")
print("Saved Retry-After: both CLI formats agree, exact signed bounds and no partial failure output.")
