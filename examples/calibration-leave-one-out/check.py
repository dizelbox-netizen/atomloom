"""Offline parity check against independently computed exact calibration slopes."""
from hashlib import sha256
import json
from pathlib import Path
import runpy
import subprocess
import sys
from tempfile import TemporaryDirectory

HERE = Path(__file__).resolve().parent
PINS = {
    "flow.loom": "3815e8e06cfbab662af479d94d3269ab8cab729624c35ad7e5172da523b2d814",
    "input.json": "f0c6a069291a2edcac03f24e37468459609187ec59914287f9a0f36a00c999e0",
    "expected.json": "951f9459bf9ebcd2300dec7df174d69440d7695168235bcbd2992e625eae1380",
    "oracle.py": "0654ea92c1bdba48482be04dc22b080adc57c57d28024f55f97ba9ed43f12e93",
}


def decode(raw):
    def closed(pairs):
        obj = dict(pairs)
        assert len(obj) == len(pairs), "duplicate JSON member"
        return obj
    return json.loads(raw, object_pairs_hook=closed)


def verify(binary, scratch):
    for name, digest in PINS.items():
        assert sha256((HERE / name).read_bytes()).hexdigest() == digest, name
    compute = runpy.run_path(str(HERE / "oracle.py"))["oracle"]
    fixture = decode((HERE / "input.json").read_bytes())
    assert compute(fixture) == decode((HERE / "expected.json").read_bytes())
    flow = HERE / "flow.loom"
    portable = scratch / "portable.json"
    sample = scratch / "sample.json"

    def cli(*args, denied=False):
        p = subprocess.run([binary, *args], cwd=scratch, stdin=subprocess.DEVNULL,
                           capture_output=True, timeout=15)
        if denied:
            assert p.returncode == 1 and not p.stdout, "expected refusal without output"
        else:
            assert p.returncode == 0 and not p.stderr, "native CLI check failed"
        return p.stdout

    portable.write_bytes(cli("compile-text", flow))

    def execute(rows, denied=False):
        value = {"measurements": rows}
        sample.write_text(json.dumps(value), encoding="utf-8")
        x = cli("run-text", flow, "--input", sample, denied=denied)
        y = cli("run", portable, "--input", sample, denied=denied)
        assert x == y, "text/portable output differs"
        if not denied:
            assert decode(x) == compute(value), "native slopes differ from exact oracle"

    rows = fixture["measurements"]
    execute(rows)
    execute(list(reversed(rows)))
    lo, hi = -(1 << 63), (1 << 63) - 1
    execute([{"tick": lo, "reading": hi}, {"tick": 0, "reading": 0},
             {"tick": hi, "reading": lo}, {"tick": 1, "reading": hi}])

    for malformed in (rows[:2], [{"tick": i, "reading": i} for i in range(17)],
                      rows + [dict(rows[0])],
                      [dict(rows[0], extra=1), *rows[1:]],
                      [dict(rows[0], reading=True), *rows[1:]],
                      [{"tick": rows[0]["tick"]}, *rows[1:]]):
        execute(malformed, denied=True)


if __name__ == "__main__":
    if len(sys.argv) != 2 or not Path(sys.argv[1]).is_absolute():
        raise SystemExit("usage: check.py /absolute/path/to/atomloom")
    with TemporaryDirectory(prefix="atomloom-calibration-omit-") as folder:
        verify(Path(sys.argv[1]), Path(folder))
    print("Calibration leave-one-out: exact text/portable parity and six refusals.")
