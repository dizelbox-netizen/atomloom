"""Offline paired attribution oracle; not a trace collector."""
from copy import deepcopy
from hashlib import sha256
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory

HERE = Path(__file__).resolve().parent
PLAN = "5c433d693a18b8e2cf1171b3d7df4710d14d3e02e91e05bd2027ae271792f080"


def check(binary, root):
    def cli(*args, error=False):
        p = subprocess.run([binary, *args], cwd=root, stdin=subprocess.DEVNULL,
                           capture_output=True, check=False, timeout=12)
        if error:
            assert p.returncode == 1 and not p.stdout
            assert json.loads(p.stderr)["code"] in {"invalid_input", "conflict", "policy_denied", "assertion_failed", "failed"}
        else:
            assert p.returncode == 0 and not p.stderr, (args[0], p.stderr)
            return p.stdout

    flow, data = HERE / "flow.loom", HERE / "input.json"
    raw_source, raw_input = flow.read_bytes(), data.read_bytes()
    assert len(raw_input) <= 256 << 10
    plain = json.loads(raw_input)
    expected = json.loads((HERE / "expected.json").read_bytes())
    assert json.loads(cli("contract-text", flow))["plan_hash"] == PLAN
    out = cli("run-text", flow, "--input", data)
    assert json.loads(out) == expected
    portable = root / "portable.json"
    portable.write_bytes(cli("compile-text", flow))
    assert cli("run", portable, "--input", data) == out
    workspace = HERE / "workspace.json"
    envelope = json.loads(workspace.read_bytes())
    assert envelope == {"format": "atomloom.studio.workspace", "version": 1,
                        "formula": raw_source.decode(), "inputs": raw_input.decode()}
    pin = sha256(workspace.read_bytes()).hexdigest()
    assert json.loads(cli("check-workspace", workspace, "--expect-workspace", pin))["plan_hash"] == PLAN
    assert cli("run-workspace", workspace, "--expect-plan", PLAN, "--expect-workspace", pin) == out

    def reject(change):
        sample = deepcopy(plain)
        change(sample)
        path = root / "invalid.json"
        path.write_text(json.dumps(sample), encoding="utf-8")
        cli("run-text", flow, "--input", path, error=True)

    reject(lambda s: s["before_bindings"][0].update(trace_id="new"))
    reject(lambda s: s["after_bindings"][1].update(comparison_key="request"))
    reject(lambda s: s["before_bindings"][2].update(span_id="root"))
    reject(lambda s: s["after_bindings"].pop())
    reject(lambda s: s["after_bindings"][0].update(extra="closed"))
    reject(lambda s: s["after_bindings"][0].update(comparison_key=""))
    reject(lambda s: s["after_bindings"][0].update(comparison_key=7))
    reject(lambda s: s.update(tick_unit=""))
    def over_cap(sample):
        sample["before"] = [
            {"trace_id": "one", "span_id": str(i), "parent_id": None, "start": 0, "end": 1}
            for i in range(129)
        ]
        sample["before_bindings"] = [
            {"trace_id": "one", "span_id": str(i), "comparison_key": f"unique-{i}"}
            for i in range(129)
        ]

    reject(over_cap)


if __name__ == "__main__":
    if len(sys.argv) != 2:
        raise SystemExit("usage: check.py TRUSTED_ATOMLOOM")
    with TemporaryDirectory(prefix="atomloom-paired-attribution-") as scratch:
        check(Path(sys.argv[1]).resolve(strict=True), Path(scratch))
    print("Paired span attribution: exact durations, unmatched observations, invalid mappings refused.")
