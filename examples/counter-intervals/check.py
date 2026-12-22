"""Compare stock text and portable runs against exact Python expectations."""
from hashlib import sha256
from itertools import product
import json
from pathlib import Path
import runpy
import subprocess
import sys
from tempfile import TemporaryDirectory

HERE = Path(__file__).resolve().parent
PINS = {
    "flow.loom": "9709f8b370b12a47b4f63b887b15dbeb7bb1596017ab7eaebf1796eaed76a1c1",
    "input.json": "8ccb1e35e07b8404fa39afcdf1d5130ab41cfab8f5c6db7471dd28607dcd40a9",
    "workspace.json": "1ac40cd86d0dc1ea7973bff9076b14acc2042db351079529d6feaec1af443bb3",
    "oracle.py": "6dc192f00c19b57b8ca80ee01a66ab49b2ffe8ddd801c9dae7858b7057a5f8ee",
    "oracle.jsonl": "3bbe5ff14b84bf1b3fa8092a22937ae566b661d6e00e33bcb43d3155fc007c3a",
}


def row(series, at, generation, value):
    return dict(series=series, at=at, generation=generation, value=value)


def verify(binary, scratch):
    for name, digest in PINS.items():
        assert sha256((HERE / name).read_bytes()).hexdigest() == digest, name
    flow, sample = HERE / "flow.loom", HERE / "input.json"
    assert json.loads((HERE / "workspace.json").read_bytes()) == dict(
        format="atomloom.studio.workspace", version=1,
        formula=flow.read_bytes().decode(), inputs=sample.read_bytes().decode(),
    )
    oracle = runpy.run_path(str(HERE / "oracle.py"))["oracle"]
    fixtures = [json.loads(line) for line in (HERE / "oracle.jsonl").read_text().splitlines()]
    assert len(fixtures) == 2 and fixtures[0]["input"] == json.loads(sample.read_bytes())
    assert [r["status"] for r in fixtures[0]["expected"]] == [
        "baseline", "baseline", "observed", "reset", "observed", "observed", "baseline", "gap"
    ]
    portable, inputs = scratch / "portable.json", scratch / "inputs.json"

    def cli(*args, denied=False):
        proc = subprocess.run([binary, *args], cwd=scratch, stdin=subprocess.DEVNULL,
                              capture_output=True, timeout=15)
        if denied:
            assert proc.returncode == 1 and not proc.stdout, "refusal must have no output"
        else:
            assert proc.returncode == 0 and not proc.stderr, "native CLI check failed"
        return proc.stdout

    portable.write_bytes(cli("compile-text", flow))

    def run(data, denied=False):
        inputs.write_text(json.dumps(data), encoding="utf-8")
        a = cli("run-text", flow, "--input", inputs, denied=denied)
        b = cli("run", portable, "--input", inputs, denied=denied)
        assert a == b, "authored and portable output differ"
        if not denied:
            return json.loads(a)

    for c in fixtures:
        assert oracle(**c["input"]) == c["expected"]
        assert run(c["input"]) == {"intervals": c["expected"]}

    # Keep each candidate independent by giving it a distinct literal series ID.
    # A shared independent sentinel between its two observations preserves interleaving.
    batches = {1: [], 3: []}
    admissible = refused = 0
    for n, (t0, t1, g0, g1, v0, v1, limit) in enumerate(product(
            (-2, 0), (0, 1, 3), (0, 1), (0, 1), (0, 1), (0, 1), (1, 3))):
        name = f"case-{n}"
        first, second = row(name, t0, g0, v0), row(name, t1, g1, v1)
        rows = [first, row("sentinel", n, 0, 0), second]
        admitted = t1 > t0 and g1 >= g0 and (g1 != g0 or v1 >= v0)
        try:
            exact = oracle(rows, limit)
        except AssertionError:
            assert not admitted
            refused += 1
        else:
            assert admitted and len(exact) == 3
            admissible += 1
            batches[limit].extend(rows)
    assert admissible + refused == 192 and admissible and refused
    for limit, rows in batches.items():
        data = dict(samples=rows, max_gap=limit)
        assert run(data) == {"intervals": oracle(**data)}

    a = row("A", 0, 1, 10)
    rejects = (
        dict(samples=[a, row("A", 0, 2, 0)], max_gap=1),
        dict(samples=[a, row("A", 2, 0, 10)], max_gap=1),
        dict(samples=[a, row("A", 2, 1, 9)], max_gap=1),
        dict(samples=[a, row("A", 1, 1, False)], max_gap=1),
        dict(samples=[a, dict(row("A", 1, 1, 10), extra=0)], max_gap=1),
        dict(samples=[a], max_gap=0),
        dict(samples=[row(f"s{i}", 0, 0, 0) for i in range(129)], max_gap=1),
        dict(samples=[row("A", i, 0, 0) for i in range(1025)], max_gap=1),
    )
    for invalid in rejects:
        run(invalid, denied=True)
    return admissible, refused, len(rejects)


if __name__ == "__main__":
    if len(sys.argv) != 2 or not Path(sys.argv[1]).is_absolute():
        raise SystemExit("usage: check.py /absolute/path/to/atomloom")
    with TemporaryDirectory(prefix="atomloom-counter-intervals-") as folder:
        admissible, refused, negatives = verify(Path(sys.argv[1]), Path(folder))
    print(f"Counter intervals: two golden fixtures, {admissible} batched native transitions; "
          f"{refused} oracle-only refusals and {negatives} dual native no-output controls.")
