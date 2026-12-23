"""Independent synthetic hand-oracle verification of both native DSL forms."""
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory

if not __debug__ or len(sys.argv) != 2:
    raise SystemExit("usage (without optimization): python3 check.py /trusted/atomloom")
binary = Path(sys.argv[1]).resolve(strict=True)
here = Path(__file__).resolve().parent
sample = json.loads((here / "input.json").read_bytes())
expected = json.loads((here / "expected.json").read_bytes())
with TemporaryDirectory() as path:
    root = Path(path)
    portable, data = root / "compiled.json", root / "input.json"

    def invoke(*args, refused=False):
        p = subprocess.run([binary, *args], cwd=root, timeout=15, stdin=subprocess.DEVNULL, capture_output=True)
        if refused:
            assert p.returncode == 1 and not p.stdout, "expected atomic refusal"
        else:
            assert p.returncode == 0 and not p.stderr, "native command failed"
        return p.stdout

    flow = here / "flow.loom"
    portable.write_bytes(invoke("compile-text", flow))

    def both(value, refused=False):
        data.write_text(json.dumps(value), encoding="utf-8")
        a = invoke("run-text", flow, "--input", data, refused=refused)
        b = invoke("run", portable, "--input", data, refused=refused)
        assert a == b
        return None if refused else json.loads(a)

    assert both(sample) == expected
    assert both(dict(sample, maximum="0")) == dict(expected, pids=dict(current_tasks=17, maximum_tasks=0, max_events=1))
    bad = dict(limits=sample["limits"]+"\nMax open files 42 99 files", memory=sample["memory"]+"\nSwap: 9007199254740992 kB",
               scheduler="1 2 3 4", files="1 2 9223372036854775808", storage=sample["storage"]+"\noops", events="launch 1")
    for key, value in bad.items():
        both(dict(sample, **{key:value}), refused=True)
    print("PASS saved Linux capacity: 2 exact cases and 6 atomic refusals in both forms")
