"""Independent oracle of the exact native authored and portable formulas."""
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory

if not __debug__ or len(sys.argv) != 2:
    raise SystemExit("usage (no optimization): python3 check.py /trusted/atomloom")
binary = Path(sys.argv[1]).resolve(strict=True)
here = Path(__file__).resolve().parent
sample = json.loads((here / "input.json").read_bytes())
expected = json.loads((here / "expected.json").read_bytes())
with TemporaryDirectory() as path:
    root = Path(path)
    portable, data = root / "compiled.json", root / "input.json"

    def call(*args, refused=False):
        p = subprocess.run([binary, *args], cwd=root, timeout=15,
                           stdin=subprocess.DEVNULL, capture_output=True)
        if refused:
            assert p.returncode == 1 and not p.stdout
        else:
            assert p.returncode == 0 and not p.stderr
        return p.stdout

    flow = here / "flow.loom"
    portable.write_bytes(call("compile-text", flow))

    def both(value, refused=False):
        data.write_text(json.dumps(value), encoding="utf-8")
        a = call("run-text", flow, "--input", data, refused=refused)
        b = call("run", portable, "--input", data, refused=refused)
        assert a == b
        return None if refused else json.loads(a)

    assert both(sample) == expected
    clean = dict(sample, mypy="Success: no issues found in 1 source file", coverage="")
    assert both(clean) == dict(expected, mypy=dict(errors=0, files_with_errors=0, checked_source_files=1), coverage=[])
    bad = dict(ctest=sample["ctest"] + "\n3/2 Test #13: extra .... Passed 0.1 sec",
               libtest=sample["libtest"] + "\ntest a::demo ... FAILED",
               eslint=sample["eslint"].replace("col 7", "col 0"),
               mypy="Found 2 errors in 3 files (checked 5 source files)",
               coverage=sample["coverage"].replace("LH:1", "LH:2"),
               container=sample["container"].replace('"stderr"', '"stdin"'))
    for key, value in bad.items():
        both(dict(sample, **{key:value}), refused=True)
    print("PASS saved CI: 2 exact cases and 6 atomic refusals in both DSL forms")
