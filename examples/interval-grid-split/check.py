"""Exact text/portable acceptance for synthetic interval-grid fragments."""
from hashlib import sha256
import json
from pathlib import Path
import runpy
import subprocess
import sys
from tempfile import TemporaryDirectory

HERE = Path(__file__).resolve().parent
PINS = {
    "flow.loom": "3760740eb56a110574b162eb039757a454435494542ef2d40ad01165bfaa32f8",
    "oracle.py": "9b0502d6533d917ce03aa328aeac6b3e67f7ce7c8ffb3a7ff6c226eeaa65b233",
    "oracle.jsonl": "0705a22e465674bf6fda41b9a756c02feafb2b73a35aac86daff040d497cf8ce",
}


def row(id_value, start, end):
    return dict(id=id_value, start=start, end=end)


def verify(binary, scratch):
    for name, digest in PINS.items():
        assert sha256((HERE / name).read_bytes()).hexdigest() == digest, name
    oracle = runpy.run_path(str(HERE / "oracle.py"))["split"]
    flow = HERE / "flow.loom"
    portable = scratch / "portable.json"
    sample = scratch / "sample.json"

    def cli(*args, denied=False):
        p = subprocess.run([binary, *args], cwd=scratch, stdin=subprocess.DEVNULL,
                           capture_output=True, timeout=15)
        if denied:
            assert p.returncode == 1 and not p.stdout, "rejection must return no result"
        else:
            assert p.returncode == 0 and not p.stderr, "offline stock CLI check failed"
        return p.stdout

    portable.write_bytes(cli("compile-text", flow))

    def execute(data, expected_count=None, denied=False):
        sample.write_text(json.dumps(data), encoding="utf-8")
        authored = cli("run-text", flow, "--input", sample, denied=denied)
        typed = cli("run", portable, "--input", sample, denied=denied)
        assert authored == typed, "text and portable differ"
        if not denied:
            expected = oracle(**data)
            assert len(expected) == expected_count
            assert json.loads(authored) == {"fragments": expected}, "fragment values or order differ"

    fixtures = (HERE / "oracle.jsonl").read_text(encoding="utf-8").splitlines()
    for line, count in zip(fixtures, (4, 2, 1, 1, 0), strict=True):
        case = json.loads(line)
        assert oracle(**case["input"]) == case["expected"]
        execute(case["input"], count)
    lo, hi = -(1 << 63), (1 << 63) - 1
    execute(dict(rows=[row("wide", lo, hi-1)], origin=lo, width=hi), 2)
    max_rows = [row(f"item-{i}", i, i+1) for i in range(128)]
    execute(dict(rows=max_rows, origin=0, width=1), 128)
    execute(dict(rows=[row("max-fragments", 0, 2048)], origin=0, width=1), 2048)

    for data in (
        dict(rows=max_rows+[row("extra", 128, 129)], origin=0, width=1),
        dict(rows=[row("ok-first", -1, 0), row("extra-fragments", 0, 2048)], origin=0, width=1),
        dict(rows=[row("underflow", lo, lo+1)], origin=0, width=5),
        dict(rows=[row("overflow", hi-1, hi)], origin=0, width=5),
        dict(rows=max_rows[:-1]+[dict(row("late", 127, 128), extra=0)], origin=0, width=1),
        dict(rows=max_rows[:-1]+[row("late-bool", False, 128)], origin=0, width=1),
        dict(rows=[row("duplicate", 0, 1), row("duplicate", 1, 2)], origin=0, width=1),
        dict(rows=[row("x", 0, 1)], origin=0, width="1"),
    ):
        execute(data, denied=True)


if __name__ == "__main__":
    if len(sys.argv) != 2 or not Path(sys.argv[1]).is_absolute():
        raise SystemExit("usage: check.py /absolute/path/to/atomloom")
    with TemporaryDirectory(prefix="atomloom-interval-grid-") as folder:
        verify(Path(sys.argv[1]), Path(folder))
    print("Interval grid: eight exact parity cases and eight no-output refusals.")
