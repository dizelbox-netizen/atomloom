"""Independently check the saved synthetic snapshot comparison."""
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory

HERE = Path(__file__).resolve().parent
GOLD = [
    ('{"labels":{"station":"A","unit":"Pa"},"metric":"pressure"}', "9007199254740993.001", "9007199254740993.002"),
    ('{"labels":{"station":"A","unit":"kPa"},"metric":"pressure"}', "1.00", "1e0"),
    ('{"labels":{"station":"B","unit":""},"metric":"pressure"}', None, "-0.00"),
    ('{"labels":{"station":"B"},"metric":"pressure"}', "-0.00", None),
]


def check(cli, work):
    def native(*args):
        return subprocess.run([cli, *args], capture_output=True, timeout=10)
    def check_ok(result):
        if result.returncode or result.stderr:
            raise SystemExit("Unexpected native failure")
        return result.stdout
    def state(reading):
        return {"present": False} if reading is None else {"present": True, "value": reading}
    flow = HERE / "flow.loom"
    sample = HERE / "input.json"
    got = check_ok(native("run-text", flow, "--input", sample))
    expected = {"changes": [{"path": [key], "before": state(old), "after": state(new)}
                            for key, old, new in GOLD]}
    if json.loads(got) != expected:
        raise SystemExit("Unexpected exact sample changes")
    portable = work / "flow.json"
    portable.write_bytes(check_ok(native("compile-text", flow)))
    if got != check_ok(native("run", portable, "--input", sample)):
        raise SystemExit("Portable and text output differ")
    valid = json.loads(sample.read_bytes())
    bad = work / "bad.json"
    for variant in [
        'pressure{station="D",unit="Pa"} 8\n',
        'pressure{station="Z",station="X"} 5\n',
        'pressure{station="Z"} 7 31 additional_tail\n',
    ]:
        bad.write_text(json.dumps({**valid, "after": valid["after"] + variant}), encoding="utf-8")
        result = native("run-text", flow, "--input", bad)
        if result.returncode != 1 or result.stdout or json.loads(result.stderr)["code"] != "invalid_input":
            raise SystemExit("Expected a fully refused snapshot")


    def run_texts(before, after):
        bad.write_text(json.dumps({"before": before, "after": after}), encoding="utf-8")
        return native("run-text", flow, "--input", bad)

    station = "б/" * 20  # 60 UTF-8 bytes; slash is part of one literal path segment.
    before = "".join(f't{i:03d}{{p="room",q="sensor"}} 10.00 {i}\n' for i in range(128))
    after = "".join(f't{i:03d}{{q="sensor",p="room"}} 10.00 {i+1000}\n' for i in reversed(range(128)))
    result = run_texts(before + f'long_sample{{place="{station}"}} 2\nother_sample 4\n',
                       after + f'long_sample{{place="{station}"}} 3\nother_sample 5\n')
    moderate = json.loads(check_ok(result))["changes"]
    keys = [
        ('{"labels":{"place":"' + station + '"},"metric":"long_sample"}', "2", "3"),
        ('{"labels":{},"metric":"other_sample"}', "4", "5"),
    ]
    if moderate != [{"path": [key], "before": state(old), "after": state(new)} for key,old,new in keys]:
        raise SystemExit("Unexpected moderate snapshot changes")

    # Fits the atom's exposition-input limit but not the formula's generic field name limit.
    too_long = "б/" * 160
    result = run_texts("",f'long_sample{{place="{too_long}"}} 3\n')
    if result.returncode != 1 or result.stdout or json.loads(result.stderr)["code"] != "invalid_input":
        raise SystemExit("Expected closed refusal of overlong encoded series identity")


if __name__ == "__main__":
    if len(sys.argv) != 2:
        raise SystemExit("usage: check.py /absolute/path/to/atomloom")
    with TemporaryDirectory(prefix="atomloom-prom-diff-") as tmp:
        check(Path(sys.argv[1]).resolve(strict=True), Path(tmp))
    print("Saved Prometheus diff: two exact lexical changes, one addition, one removal; safe refusals.")
