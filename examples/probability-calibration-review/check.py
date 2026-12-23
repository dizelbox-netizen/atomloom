"""Pinned native CLI proof using independently evaluated exact probabilities."""
import argparse
from fractions import Fraction
import hashlib
import json
from pathlib import Path
import random
import subprocess
import tempfile

HERE = Path(__file__).resolve().parent
MAX = (1 << 63) - 1


def ratio(x):
    return {"numerator": str(x.numerator), "denominator": str(x.denominator)}


def calibration(rows, scale, bins):
    probabilities = [(Fraction(r["score"], scale), r["actual"]) for r in rows]
    result = []
    for i in range(bins):
        group = [
            (p, y) for p, y in probabilities
            if Fraction(i, bins) <= p and
            (p < Fraction(i + 1, bins) or i == bins - 1 and p == 1)
        ]
        n = len(group)
        positives = sum(y for p, y in group)
        total = sum((p for p, y in group), Fraction(0))
        result.append({
            "index": i, "count": n, "positive_count": positives,
            "predicted_sum": str(int(total * scale)),
            "mean_predicted_probability": ratio(total / n) if n else None,
            "observed_positive_fraction": ratio(Fraction(positives, n)) if n else None,
        })
    squared = sum(((p - int(y)) ** 2 for p, y in probabilities), Fraction(0))
    return {"count": len(rows), "scale": scale, "brier": ratio(squared / len(rows)), "bins": result}


def auc(rows):
    p = [r["score"] for r in rows if r["actual"]]
    n = [r["score"] for r in rows if not r["actual"]]
    wins = sum(a > b for a in p for b in n)
    ties = sum(a == b for a in p for b in n)
    pairs = len(p) * len(n)
    return {
        "positives": len(p), "negatives": len(n), "concordant_pairs": wins,
        "tied_pairs": ties, "discordant_pairs": pairs - wins - ties,
        "auc": (lambda v: {"numerator": v.numerator, "denominator": v.denominator})(
            Fraction(2 * wins + ties, 2 * pairs)
        ) if pairs else None,
    }


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("cli", type=Path)
    p.add_argument("--expected-cli-sha256", required=True)
    args = p.parse_args()
    cli = args.cli.resolve(strict=True)
    assert hashlib.sha256(cli.read_bytes()).hexdigest() == args.expected_cli_sha256

    def call(*argv):
        return subprocess.run([str(cli), *map(str, argv)], capture_output=True, timeout=20)

    def test(formula, canonical, path, data, want=None, reject=False):
        path.write_text(json.dumps(data, separators=(",", ":")), encoding="utf-8")
        a = call("run-text", formula, "--input", path)
        b = call("run", canonical, "--input", path)
        if reject:
            assert a.returncode != 0 and b.returncode != 0 and not a.stdout and not b.stdout
            assert a.stderr == b.stderr
        else:
            assert a.returncode == b.returncode == 0 and not a.stderr and not b.stderr
            assert a.stdout == b.stdout and json.loads(a.stdout) == want

    compiled = call("compile-text", HERE / "flow.loom")
    assert compiled.returncode == 0 and not compiled.stderr
    assert json.loads(compiled.stdout) == json.loads((HERE / "flow.loom.json").read_bytes())
    with tempfile.TemporaryDirectory(prefix="atomloom-calibration-proof-") as tmp:
        temp = Path(tmp)
        path = temp / "input.json"
        data = json.loads((HERE / "input.json").read_bytes())
        want = {}
        for key in ("baseline", "candidate"):
            want[key + "_calibration"] = calibration(data[key], data["scale"], data["bins"])
            want[key + "_auc"] = auc(data[key])
        assert want == json.loads((HERE / "expected.json").read_bytes())
        test(HERE / "flow.loom", HERE / "flow.loom.json", path, data, want)

        # AUC has a smaller row cap; exercise the new atom independently.
        formula = temp / "direct.loom"
        formula.write_text(
            "loom 1;\nformula direct-calibration;\ninput rows: records;\n"
            "input scale: int64;\ninput bins: int64;\n"
            "let result = metrics.binary_probability_calibration_int@1.0.0("
            "rows=$inputs.rows, scale=$inputs.scale, bins=$inputs.bins);\n"
            "output result = $steps.result;\n"
        )
        canonical = temp / "direct.loom.json"
        compiled = call("compile-text", formula)
        assert compiled.returncode == 0 and not compiled.stderr
        canonical.write_bytes(compiled.stdout)

        def data(scores, labels, scale, bins):
            return {"rows": [{"score": s, "actual": y} for s, y in zip(scores, labels)],
                    "scale": scale, "bins": bins}

        cases = [
            data([0, 100], [False, True], 100, 4),
            data([100, 0], [False, True], 100, 4),
            data([0, 25, 50, 75, 100], [False, True, False, False, True], 100, 4),
            data([0, 1, 2, 3], [True, False, True, False], 3, 128),
            data([0, 1, MAX // 2, MAX - 1, MAX], [True, False, True, False, True], MAX, 128),
            data([MAX] * 8192, [True] * 8192, MAX, 1),
            data([MAX] * 8192, [False] * 8192, MAX, 128),
        ]
        rng = random.Random(20261223)
        for scale, bins in ((1, 1), (3, 2), (7, 5), (100, 10), (MAX, 127)):
            scores = [rng.randrange(scale + 1) for _ in range(37)]
            labels = [bool(rng.getrandbits(1)) for _ in scores]
            cases.extend((data(scores, labels, scale, bins), data(scores[::-1], labels[::-1], scale, bins)))
        for d in cases:
            want = calibration(d["rows"], d["scale"], d["bins"])
            test(formula, canonical, path, d, {"result": want})

        good = data([0], [False], 1, 1)
        bad = [{**good, "rows": rows} for rows in (
            [], [{"score": -1, "actual": True}], [{"score": 2, "actual": True}],
            [{"score": True, "actual": True}], [{"score": 1, "actual": 1}],
            [{"score": 1, "actual": None}], [{"score": 1}],
            [{"score": 1, "actual": True, "extra": 0}],
            [{"score": 0, "actual": False}] * 8193,
        )]
        bad.extend(({**good, "scale": s} for s in (0, -1)))
        bad.extend(({**good, "bins": b} for b in (0, -1, 129)))
        for d in bad:
            test(formula, canonical, path, d, reject=True)
    print(f"PASS example same exact AUC, Brier 1/25 vs 4/25; {len(cases)} direct Fraction cases, {len(bad)} whole-result refusals; both DSL forms")


if __name__ == "__main__":
    main()
