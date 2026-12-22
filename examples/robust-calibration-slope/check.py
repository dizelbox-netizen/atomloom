"""Independent exact calibration-data oracle, without outside dependencies."""
from fractions import Fraction
from hashlib import sha256
from itertools import combinations
import json
from pathlib import Path
from statistics import median
import subprocess
import sys
from tempfile import TemporaryDirectory

HERE = Path(__file__).resolve().parent


def check(binary, directory):
    authored = HERE / "flow.loom"
    sample = json.loads((HERE / "input.json").read_bytes())["measurements"]
    path = directory / "input.json"
    portable = directory / "portable.json"

    def run(*args):
        p = subprocess.run([binary, *args], cwd=directory, stdin=subprocess.DEVNULL,
                           capture_output=True, timeout=15, check=True)
        assert not p.stderr
        return p.stdout

    workspace = HERE / "workspace.json"
    exact = workspace.read_bytes()
    pin = "bd59ebdfb33eaf3dc356446da0ebe24b843a915e4db1ea923afd0e56dfbb3103"
    assert sha256(exact).hexdigest() == pin
    assert json.loads(exact) == {
        "format": "atomloom.studio.workspace", "version": 1,
        "formula": authored.read_bytes().decode(), "inputs": (HERE / "input.json").read_bytes().decode(),
    }
    assert run("run-workspace", workspace, "--expect-plan",
               "e1dc22b13cc76c975881038b82c010999bc58068058a9bff8fd065d4b140dfd6",
               "--expect-workspace", pin) == run("run-text", authored, "--input", HERE / "input.json")
    portable.write_bytes(run("compile-text", authored))
    clean = [dict(tick=i, reading=2*i) for i in range(5)]
    for samples, robust, ols in ((sample, 2, Fraction(102, 5)),
                                 (sample[::-1], 2, Fraction(102, 5)), (clean, 2, 2)):
        path.write_text(json.dumps({"measurements": samples}), encoding="utf-8")
        pairs = [Fraction(b["reading"]-a["reading"], b["tick"]-a["tick"])
                 for a, b in combinations(samples, 2)]
        assert median(pairs) == robust
        xbar = Fraction(sum(r["tick"] for r in samples), len(samples))
        ybar = Fraction(sum(r["reading"] for r in samples), len(samples))
        cov = sum((r["tick"]-xbar)*(r["reading"]-ybar) for r in samples)
        var = sum((r["tick"]-xbar)**2 for r in samples)
        assert cov/var == ols
        raw = run("run-text", authored, "--input", path)
        assert run("run", portable, "--input", path) == raw
        result = json.loads(raw)

        def dto(value):
            f = Fraction(value)
            return {"numerator": str(f.numerator), "denominator": str(f.denominator)}

        assert result == {
            "robust": {"count": len(samples), "pair_count": len(pairs), "slope": dto(robust)},
            "ordinary": {"count": len(samples), "slope": dto(ols), "intercept": dto(ybar-ols*xbar)},
        }


if __name__ == "__main__":
    if len(sys.argv) != 2:
        raise SystemExit("usage: check.py TRUSTED_ATOMLOOM")
    with TemporaryDirectory(prefix="atomloom-slope-oracle-") as temp:
        check(Path(sys.argv[1]).resolve(strict=True), Path(temp))
    print("Calibration slopes: independent exact Fraction oracle and portable/Studio parity.")
