"""Independent offline event matching fixture and bounded brute-force oracle."""
import argparse
import functools
import hashlib
import json
from pathlib import Path
import subprocess
import tempfile

HERE = Path(__file__).resolve().parent
MIN = -(1 << 63)
MAX = (1 << 63) - 1


def maximum(data):
    e, o, early, late = (data[k] for k in ("expected", "observed", "early", "late"))
    @functools.lru_cache(None)
    def visit(i, used):
        if i == len(e):
            return 0
        best = visit(i + 1, used)
        for j, actual in enumerate(o):
            if not used & (1 << j) and -early <= actual - e[i] <= late:
                best = max(best, 1 + visit(i + 1, used | (1 << j)))
        return best
    return visit(0, 0)


def verify(data, result):
    assert set(result) == {"matching", "matched_count", "unmatched_expected_count", "unmatched_observed_count"}
    e, o, early, late = (data[k] for k in ("expected", "observed", "early", "late"))
    matching = result["matching"]
    assert set(matching) == {"pairs", "unmatched_expected", "unmatched_observed"}
    pairs = matching["pairs"]
    assert len(pairs) == maximum(data) == result["matched_count"]
    ep, op = [], []
    for r in pairs:
        assert set(r) == {"expected_index", "expected_tick", "observed_index", "observed_tick", "lag"}
        i, j = r["expected_index"], r["observed_index"]
        assert type(i) is int and type(j) is int and 0 <= i < len(e) and 0 <= j < len(o)
        assert r["expected_tick"] == e[i] and r["observed_tick"] == o[j]
        assert r["lag"] == o[j] - e[i] and -early <= r["lag"] <= late
        ep.append(i)
        op.append(j)
    assert ep == sorted(set(ep)) and op == sorted(set(op))
    for key, ticks, paired in (("unmatched_expected", e, ep), ("unmatched_observed", o, op)):
        rows = matching[key]
        unused = [i for i in range(len(ticks)) if i not in paired]
        assert rows == [{"index": i, "tick": ticks[i]} for i in unused]
        assert result[key + "_count"] == len(rows)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("cli", type=Path)
    parser.add_argument("--expected-cli-sha256", required=True)
    args = parser.parse_args()
    cli = args.cli.resolve(strict=True)
    assert hashlib.sha256(cli.read_bytes()).hexdigest() == args.expected_cli_sha256
    def command(*argv):
        return subprocess.run([str(cli), *map(str, argv)], capture_output=True, timeout=10)
    compiled = command("compile-text", HERE / "flow.loom")
    assert compiled.returncode == 0 and not compiled.stderr
    assert json.loads(compiled.stdout) == json.loads((HERE / "flow.loom.json").read_bytes())
    with tempfile.TemporaryDirectory(prefix="atomloom-event-reconcile-") as temp:
        path = Path(temp) / "input.json"
        def both(data, reject=False):
            path.write_text(json.dumps(data, separators=(",", ":")), encoding="utf-8")
            a, b = (command("run-text", HERE / "flow.loom", "--input", path),
                    command("run", HERE / "flow.loom.json", "--input", path))
            if reject:
                assert a.returncode != 0 and b.returncode != 0 and not a.stdout and not b.stdout and a.stderr == b.stderr
                return None
            assert a.returncode == b.returncode == 0 and not a.stderr and not b.stderr and a.stdout == b.stdout
            result = json.loads(a.stdout)
            verify(data, result)
            return result
        saved = json.loads((HERE / "input.json").read_bytes())
        assert both(saved) == json.loads((HERE / "expected.json").read_bytes())
        def case(e, o, early, late):
            return {"expected": e, "observed": o, "early": early, "late": late}
        greedy = both(case([0, 10], [9], 2, 10))
        assert greedy["matching"]["pairs"][0]["expected_index"] == 0
        for data in (
            case([10,20],[8,25],2,5), case([0,0,0],[0,0],0,0),
            case([MIN],[-1],0,MAX), case([MAX],[0],MAX,0),
            case([MIN],[MAX],MAX,MAX), case([MAX],[MIN],MAX,MAX),
            case([0],[MIN],MAX,MAX), case([],[],0,0),
            case([],[-1,-1],0,0), case([1,1],[],0,0),
        ):
            both(data)
        for bad in (
            case([1,0],[],0,0), case([],[1,0],0,0), case([True],[],0,0),
            case([0],[0],-1,0), case([0],[0],0,-1), case([0]*8193,[],0,0),
        ):
            both(bad, reject=True)
    print("PASS exact 12 fixtures, earliest-not-nearest guard, 6 whole-result refusals; both DSL forms; independent maximum-cardinality oracle")


if __name__ == "__main__":
    main()
