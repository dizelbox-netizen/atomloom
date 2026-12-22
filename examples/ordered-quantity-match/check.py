"""Check independent exact quantity matching and offline text/portable parity."""
import hashlib
import json
from pathlib import Path
import runpy
import subprocess
import sys
from tempfile import TemporaryDirectory

HERE = Path(__file__).resolve().parent
PINS = {
    "flow.loom": "b5753046c61f267d3f46956f3b50c6cdfe1244293331380f85c238c4dc730cc8",
    "oracle.py": "d7b8327603530660802b471f6e33c8ba144bd2f1020259a17961c13a1f5df63f",
    "oracle.jsonl": "3f7f7081f99b480ea35fff340f2a1db3ca693c13c30333f9f94af7fda640fcb5",
}


def verify(binary, scratch):
    for n, pin in PINS.items():
        assert hashlib.sha256((HERE / n).read_bytes()).hexdigest() == pin, n
    oracle = runpy.run_path(str(HERE / "oracle.py"))["oracle"]
    flow, portable = HERE / "flow.loom", scratch / "portable.json"
    inputs = scratch / "inputs.json"

    def cli(*args, invalid=False):
        p = subprocess.run([binary, *args], cwd=scratch, stdin=subprocess.DEVNULL,
                           capture_output=True, timeout=15)
        if invalid:
            assert p.returncode == 1 and not p.stdout, "refusal must return no result"
        else:
            assert p.returncode == 0 and not p.stderr, "native CLI check failed"
        return p.stdout

    portable.write_bytes(cli("compile-text", flow))

    def check(value, invalid=False):
        inputs.write_text(json.dumps(value), encoding="utf-8")
        text = cli("run-text", flow, "--input", inputs, invalid=invalid)
        typed = cli("run", portable, "--input", inputs, invalid=invalid)
        assert text == typed
        if invalid:
            return
        matched = oracle(**value)
        assert json.loads(text) == {"allocation": matched}
        for side in "supply", "demand":
            remaining = {r["id"]: r["quantity"] for r in matched[side+"_remaining"]}
            for r in value[side]:
                assert r["quantity"] == remaining.get(r["id"], 0) + sum(
                    m["quantity"] for m in matched["matches"] if m[side+"_id"] == r["id"])

    def row(id, key="A", quantity=1):
        return dict(id=id, key=key, quantity=quantity)

    cases = [json.loads(line) for line in (HERE / "oracle.jsonl").read_text().splitlines()]
    for case in cases:
        assert oracle(**case["input"]) == case["expected"]
        check(case["input"])
    data = cases[0]["input"]
    check(dict(supply=data["supply"][::-1], demand=data["demand"][::-1]))
    supply = [row(f"s{i}", quantity=2) for i in range(128)]
    demand = [row(f"d{i}", quantity=(1 if i == 0 else 2)) for i in range(128)]
    assert len(oracle(supply, demand)["matches"]) == 255
    check(dict(supply=supply, demand=demand))

    check(dict(supply=supply+[row("extra")], demand=[]), invalid=True)
    check(dict(supply=[], demand=demand+[row("extra")]), invalid=True)
    check(dict(supply=[row("s"), row("s", key="B")], demand=[]), invalid=True)
    check(dict(supply=supply, demand=[row("d"), row("tail", quantity=True)]), invalid=True)
    check(dict(supply=supply, demand=[row("d"), dict(row("tail"), extra=1)]), invalid=True)
    check(dict(supply=[row("s")], demand=[row("d", quantity="1")]), invalid=True)


if __name__ == "__main__":
    if len(sys.argv) != 2 or not Path(sys.argv[1]).is_absolute():
        raise SystemExit("usage: check.py /absolute/path/to/atomloom")
    with TemporaryDirectory(prefix="atomloom-quantity-match-") as folder:
        verify(Path(sys.argv[1]), Path(folder))
    print("Ordered quantity matching: six exact positives and six no-output refusals.")
