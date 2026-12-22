"""Compare stock text and portable output with independent pair enumeration."""
from itertools import combinations
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory

ROOT = Path(__file__).resolve().parent
LO, HI = -(2**63), 2**63 - 1


def fixture(rows):
    return [{"id": sid, "start": s, "end": e} for sid, s, e in rows]


SAMPLE = fixture([("touch", 3, 8), ("tie-z", 1, 3), ("outer", -2, 9),
                  ("tie-a", 1, 5), ("far", 9, 10)])


def oracle(rows, limit):
    # Unordered pair enumeration is independent of the stock heap sweep.
    # Rank selected pairs by the later/earlier (start,source_index) order.
    ranked = []
    for (i, a), (j, b) in combinations(enumerate(rows), 2):
        start, end = max(a["start"], b["start"]), min(a["end"], b["end"])
        if start >= end:
            continue
        oi, oj = (a["start"], i), (b["start"], j)
        if oi > oj:
            a, b, oi, oj = b, a, oj, oi
        ranked.append((oj, oi, {"left_id": a["id"], "right_id": b["id"], "start": start, "end": end}))
    ranked.sort(key=lambda r: r[:2])
    return {"audit": {"pair_count": len(ranked), "witnesses": [r[2] for r in ranked[:limit]],
                      "truncated": len(ranked) > limit}}


def verify(binary):
    assert json.loads((ROOT / "input.json").read_bytes()) == {"rows": SAMPLE, "witness_limit": 3}
    assert json.loads((ROOT / "expected.json").read_bytes()) == oracle(SAMPLE, 3)
    with TemporaryDirectory(prefix="atomloom-interval-overlap-") as tmp:
        req = Path(tmp) / "input.json"
        source, portable = ROOT / "flow.loom", ROOT / "flow.loom.json"

        def run(*args):
            return subprocess.run([binary, *args], cwd=tmp, capture_output=True, timeout=10)

        built = run("compile-text", source)
        assert built.returncode == 0 and built.stdout == portable.read_bytes()

        def compare(rows, limit, wanted):
            req.write_text(json.dumps({"rows": rows, "witness_limit": limit}), encoding="utf-8")
            a = run("run-text", source, "--input", req)
            b = run("run", portable, "--input", req)
            if wanted is None:
                assert a.returncode == b.returncode == 1 and not a.stdout and not b.stdout
            else:
                assert a.returncode == b.returncode == 0, (a.stderr, b.stderr)
                assert a.stdout == b.stdout and json.loads(a.stdout) == wanted

        dense = fixture([(f"dense-{i}", LO, HI) for i in range(512)])
        signed = fixture([("last", 0, HI), ("edge", LO, 0), ("all", LO, HI), ("nested", -2, -1)])
        assert oracle(dense, 32)["audit"]["pair_count"] == 130816
        for rows, limit in [(SAMPLE, 3), (SAMPLE, 0), (list(reversed(SAMPLE)), 64), (signed, 64),
                            (dense, 32), ([], 0), (fixture([(str(i), 2*i, 2*i+1) for i in range(512)]), 64)]:
            compare(rows, limit, oracle(rows, limit))
        for rows, limit in [(SAMPLE + [SAMPLE[0]], 0), (dense + dense + [dict(id="extra", start=0, end=1)], 0),
                            (SAMPLE + [dict(id="late", start=9, end=9)], 1), (SAMPLE, 65)]:
            compare(rows, limit, None)
    print("Single interval set: exact signed endpoints, 512 dense = 130816, 32 bounded witnesses, stock text/portable parity.")


if __name__ == "__main__":
    if len(sys.argv) != 2 or not Path(sys.argv[1]).is_absolute():
        raise SystemExit("usage: check.py /absolute/path/to/atomloom")
    verify(Path(sys.argv[1]).resolve(strict=True))
