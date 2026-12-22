"""Check the ordinary CLI path for saved trace log correlation."""
import json
from pathlib import Path
import subprocess
import sys
import tempfile


HERE = Path(__file__).resolve().parent
CLI = Path(sys.argv[1]).resolve()


def run(*args, bad=False):
    process = subprocess.run([CLI, *args], capture_output=True, check=False, timeout=10)
    if bad:
        assert process.returncode != 0 and process.stdout == b"", process
        err = json.loads(process.stderr)
        assert err["code"] in {"invalid_input", "invalid_version", "limit"}, err
        assert b"synthetic-private-looking-marker" not in process.stderr
        return
    assert process.returncode == 0 and not process.stderr, process
    return process.stdout


flow = HERE / "flow.loom"
portable = HERE / "flow.loom.json"
sample = HERE / "input.json"
assert run("compile-text", flow) == portable.read_bytes()
result = run("run-text", flow, "--input", sample)
assert result == run("run", portable, "--input", sample)
expected = json.loads((HERE / "expected.json").read_bytes())
assert json.loads(result) == expected
assert len(expected["correlated"]) == len(expected["gateway_only"]) == len(expected["worker_only"]) == 1
linked = expected["correlated"][0]
assert len(linked["gateway_logs"]) == len(linked["worker_logs"]) == 2
assert linked["worker_logs"][0] == linked["worker_logs"][1]
assert linked["gateway_logs"][0]["parent_id"] != linked["worker_logs"][0]["parent_id"]
assert expected["gateway_only"][0]["logs"][0]["trace_flags"] == 128
assert not expected["gateway_only"][0]["logs"][0]["sampled"]
assert expected["worker_only"][0]["logs"][0]["trace_flags"] == 255
assert expected["worker_only"][0]["logs"][0]["sampled"]
assert "traceparent" not in result.decode() and b"unprojected" not in result
with tempfile.TemporaryDirectory(prefix="atomloom-saved-trace-") as temp:
    path = Path(temp) / "input.json"
    fixture = json.loads(sample.read_bytes())
    good = fixture["gateway_logs"][0]
    for wrong in [
        {"worker_logs": [{**good, "traceparent": "synthetic-private-looking-marker"}]},
        {"worker_logs": [{**good, "traceparent": "01" + good["traceparent"][2:]}]},
        {"gateway_logs": [{**good, "message": "x" * 513}]},
        {"worker_logs": [good] * 33},
    ]:
        path.write_text(json.dumps({**fixture, **wrong}))
        run("run-text", flow, "--input", path, bad=True)
        run("run", portable, "--input", path, bad=True)
print("Saved trace logs: exact trace-ID correlation, duplicate rows and both unmatched sides; authored/portable CLI agree.")
