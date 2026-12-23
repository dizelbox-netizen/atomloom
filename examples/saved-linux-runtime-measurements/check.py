"""Offline authored and portable parity against an independent hand oracle."""
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory

if not __debug__ or len(sys.argv) != 2:
    raise SystemExit("usage (no optimization): python3 check.py /trusted/path/to/atomloom")
binary = Path(sys.argv[1]).resolve(strict=True)
here = Path(__file__).resolve().parent
sample = json.loads((here / "input.json").read_bytes())
expected = json.loads((here / "expected.json").read_bytes())
with TemporaryDirectory() as directory:
    scratch = Path(directory)
    portable, inputs = scratch / "compiled.json", scratch / "inputs.json"

    def call(*args, refused=False):
        r = subprocess.run([binary, *args], cwd=scratch, timeout=15,
                           stdin=subprocess.DEVNULL, capture_output=True)
        if refused:
            assert r.returncode == 1 and not r.stdout, "expected atomic refusal"
        else:
            assert r.returncode == 0 and not r.stderr, "native command failed"
        return r.stdout

    flow = here / "flow.loom"
    portable.write_bytes(call("compile-text", flow))

    def both(value, refused=False):
        inputs.write_text(json.dumps(value), encoding="utf-8")
        a = call("run-text", flow, "--input", inputs, refused=refused)
        b = call("run", portable, "--input", inputs, refused=refused)
        assert a == b
        return None if refused else json.loads(a)

    assert both(sample) == expected
    assert both(dict(sample, disks="")) == dict(expected, disks=[])
    bad = dict(pages="1 2 3 4 5 6", uptime="1.2 2.00",
               network=sample["network"] + "\nsecond: 1",
               disks=sample["disks"] + "\n08 01 second 1 0 2 0 3 0 4 0 5 6 7",
               cpu=sample["cpu"] + "\nunknown 0", memory=sample["memory"] + "\npgfault 3")
    for key, value in bad.items():
        both(dict(sample, **{key: value}), refused=True)
    print("PASS saved runtime: 2 exact cases, 6 atomic refusals, both DSL forms")
