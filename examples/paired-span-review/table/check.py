"""Check the opt-in flat presentation and preserve the nested report."""
from hashlib import sha256
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory

HERE = Path(__file__).resolve().parent
PLAN = "47378873ed4b011dd73e94b07611e54d88bf599e605a68e2be44b87ed2b0eb62"


def row(key, before, after):
    result = {"comparison_key": key, "before_observed": before is not None,
              "after_observed": after is not None}
    for side, values in (("before", before), ("after", after)):
        values = values if values is not None else (None, None, None)
        for metric, value in zip(("wall_ticks", "child_union_ticks", "uncovered_ticks"), values):
            result[f"{side}_{metric}"] = value
    return result


def check(binary, base, root):
    def call(*args):
        p = subprocess.run([binary, *args], cwd=root, stdin=subprocess.DEVNULL,
                           capture_output=True, check=False, timeout=15)
        assert p.returncode == 0 and not p.stderr, (args[0], p.stderr)
        return p.stdout

    small_expected = [
        row("read", (4, 0, 4), (4, 0, 4)),
        row("before-only", (3, 0, 3), None),
        row("request", (10, 5, 5), (10, 8, 2)),
        row("after-only", None, (5, 0, 5)),
    ]
    flow, workspace, sample = HERE / "flow.loom", HERE / "workspace.json", base / "input.json"
    base_flow = base / "flow.loom"
    assert json.loads(call("contract-text", flow))["plan_hash"] == PLAN
    wrap = json.loads(workspace.read_bytes())
    assert wrap == {"format": "atomloom.studio.workspace", "version": 1,
                    "inputs": sample.read_bytes().decode(), "formula": flow.read_bytes().decode()}
    text = call("run-text", flow, "--input", sample)
    got = json.loads(text)
    assert got.pop("rows") == small_expected
    assert got == json.loads((base / "expected.json").read_bytes())
    assert got == json.loads(call("run-text", base_flow, "--input", sample))
    portable = root / "bundle.json"
    portable.write_bytes(call("compile-text", flow))
    assert call("run", portable, "--input", sample) == text
    pin = sha256(workspace.read_bytes()).hexdigest()
    assert call("run-workspace", workspace, "--expect-plan", PLAN, "--expect-workspace", pin) == text

    def forest(side, span):
        times = [{"trace_id": side, "span_id": f"{i:03}", "parent_id": None, "start": 0, "end": span}
                 for i in range(128)]
        labels = [{"trace_id": side, "span_id": f"{i:03}", "comparison_key": f"{side}-{i:03}"}
                  for i in range(128)]
        return times, labels

    before, bm = forest("before", 9223372036854775807)
    after, am = forest("after", 3)
    full = root / "large.json"
    full.write_text(json.dumps({"before": before, "after": after, "before_bindings": bm,
                                "after_bindings": am, "tick_unit": "fixture ticks"},
                               separators=(",", ":")), encoding="utf-8")
    result = call("run-text", flow, "--input", full)
    observed = json.loads(result)
    expected = [row(f"before-{i:03}", (9223372036854775807, 0, 9223372036854775807), None)
                for i in range(128)]
    expected += [row(f"after-{i:03}", None, (3, 0, 3)) for i in range(128)]
    assert observed.pop("rows") == expected
    assert observed == json.loads(call("run-text", base_flow, "--input", full))
    assert full.stat().st_size < 256 << 10 and len(result) < 512 << 10
    print(f"CLI: exact 4 and 256 rows, unchanged pairs; large input/result {full.stat().st_size}/{len(result)} bytes.")


if __name__ == "__main__":
    if len(sys.argv) != 3:
        raise SystemExit("usage: check.py TRUSTED_ATOMLOOM PAIRED_SPAN_EXAMPLE")
    binary, base = (Path(arg).resolve(strict=True) for arg in sys.argv[1:])
    with TemporaryDirectory(prefix="atomloom-paired-span-table-") as tmp:
        check(binary, base, Path(tmp))
