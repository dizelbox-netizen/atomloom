"""Check a saved SSE round-trip using the ordinary offline CLI."""
import json
from pathlib import Path
import subprocess
import sys
import tempfile


HERE = Path(__file__).resolve().parent
CLI = Path(sys.argv[1]).resolve()


def call(*args, bad=False):
    p = subprocess.run([CLI, *args], capture_output=True, check=False, timeout=10)
    if bad:
        assert p.returncode != 0 and p.stdout == b"", p
        err = json.loads(p.stderr)
        assert err["code"] in {"invalid_input", "limit"}, err
        assert b"do-not-echo" not in p.stderr, p
        return None
    assert p.returncode == 0 and not p.stderr, p
    return p.stdout


flow, portable, inputs = [HERE / name for name in ["flow.loom", "flow.loom.json", "input.json"]]
assert call("compile-text", flow) == portable.read_bytes()
want = json.loads((HERE / "expected.json").read_bytes())
raw = call("run-text", flow, "--input", inputs)
assert raw == call("run", portable, "--input", inputs)
assert raw == call("run-text", flow, "--input", inputs)
assert json.loads(raw) == want
assert want["replayed"] == json.loads(inputs.read_bytes())["rows"] and want["replay_count"] == 3
with tempfile.TemporaryDirectory(prefix="atomloom-sse-roundtrip-") as temp:
    path = Path(temp) / "bad.json"
    good = {"event": "message", "data": "quiet", "last_event_id": "local-01"}
    for bad in (
        {**good, "last_event_id": "do-not-echo\0"},
        {**good, "event": "mock\nnext"},
        {**good, "data": "a\r\ndo-not-echo"},
        {**good, "data": "x" * (65536 - len("data:") + 1)},
        {**good, "extra": "do-not-echo"},
    ):
        path.write_text(json.dumps({"rows": [good, bad]}))
        call("run-text", flow, "--input", path, bad=True)
        call("run", portable, "--input", path, bad=True)
    path.write_text('{"rows":[{"event":"message","event":"do-not-echo","data":"","last_event_id":""}]}')
    call("run-text", flow, "--input", path, bad=True)
print("Saved SSE encoder: exact canonical transcript and three replayed records, byte parity in both CLI formats.")
