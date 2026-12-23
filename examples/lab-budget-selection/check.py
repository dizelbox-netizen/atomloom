"""Independent exhaustive subset oracle for an exact pinned native CLI."""
import argparse
import hashlib
import json
from pathlib import Path
import random
import subprocess
import tempfile

HERE = Path(__file__).resolve().parent
MAX = (1 << 63) - 1


def result(rows, capacity, indices):
    selected = [{"ordinal": i, **rows[i]} for i in indices]
    cost = sum(r["cost"] for r in selected)
    return {"plan": {"capacity": capacity, "total_cost": cost,
                     "remaining_capacity": capacity - cost,
                     "total_value": str(sum(r["value"] for r in selected)),
                     "selected": selected},
            "selected_count": len(selected)}


def exhaustive(data):
    rows, capacity = data["rows"], data["capacity"]
    assert len(rows) <= 12
    best = None
    for mask in range(1 << len(rows)):
        selected = [i for i in range(len(rows)) if mask & (1 << i)]
        cost = sum(rows[i]["cost"] for i in selected)
        if cost > capacity:
            continue
        value = sum(rows[i]["value"] for i in selected)
        score = (-value, cost, mask)
        if best is None or score < best[0]:
            best = score, selected
    return result(rows, capacity, best[1])


def build(costs, values, capacity):
    return {"rows": [{"id": f"item-{i}", "cost": c, "value": v}
                     for i, (c, v) in enumerate(zip(costs, values))],
            "capacity": capacity}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("cli", type=Path)
    parser.add_argument("--expected-cli-sha256", required=True)
    args = parser.parse_args()
    cli = args.cli.resolve(strict=True)
    assert hashlib.sha256(cli.read_bytes()).hexdigest() == args.expected_cli_sha256

    def command(*argv):
        return subprocess.run([str(cli), *map(str, argv)], capture_output=True, timeout=15)

    text, canonical = HERE / "flow.loom", HERE / "flow.loom.json"
    compiled = command("compile-text", text)
    assert compiled.returncode == 0 and not compiled.stderr
    assert json.loads(compiled.stdout) == json.loads(canonical.read_bytes())
    with tempfile.TemporaryDirectory(prefix="atomloom-budget-proof-") as tmp:
        path = Path(tmp) / "input.json"
        def both(data, want=None, reject=False):
            path.write_text(json.dumps(data, separators=(",", ":")), encoding="utf-8")
            a, b = command("run-text", text, "--input", path), command("run", canonical, "--input", path)
            if reject:
                assert a.returncode != 0 and b.returncode != 0 and not a.stdout and not b.stdout
                assert a.stderr == b.stderr
                return
            assert a.returncode == b.returncode == 0 and not a.stderr and not b.stderr, (a.stderr,b.stderr)
            assert a.stdout == b.stdout and json.loads(a.stdout) == want
        sample = json.loads((HERE / "input.json").read_bytes())
        assert exhaustive(sample) == json.loads((HERE / "expected.json").read_bytes())
        both(sample, exhaustive(sample))
        # Greedy A,D value17 without E; exact B,C value18, then add free E once.
        before = {"rows": sample["rows"][:-1], "capacity": 10}
        both(before, exhaustive(before))
        cases = [
            build([], [], 0), build([0,0,0],[0,1,1],0),
            build([1,2],[1,1],2), build([1,1,1],[7,7,7],1),
            build([1,1,2],[2,2,4],2), build([MAX,0,1],[MAX,MAX,MAX],1),
            build([8192,8193,0],[MAX,MAX,MAX],8192),
            build([0,0,0],[MAX,MAX,MAX],8192),
            {"rows":[{"id":"é","cost":1,"value":3},{"id":"e\u0301","cost":1,"value":3}],"capacity":2},
        ]
        rng = random.Random(20261223)
        for n in range(1,13):
            for _ in range(4):
                cases.append(build([rng.randrange(9) for _ in range(n)],
                                   [rng.randrange(13) for _ in range(n)], rng.randrange(20)))
        for d in cases:
            both(d, exhaustive(d))
        # Exact maximal row and capacity caps with total > signed int64.
        d = build([0]*128,[MAX]*128,8192)
        both(d, result(d["rows"],d["capacity"],list(range(128))))
        d = build([64]*128,[MAX]*128,8192)
        both(d, result(d["rows"],d["capacity"],list(range(128))))
        valid = build([1],[1],1)
        bad = [dict(valid,capacity=x) for x in (-1,8193,True)]
        bad += [dict(valid,rows=rows) for rows in (
            build([0]*129,[1]*129,0)["rows"],
            [{"id":"x","cost":-1,"value":1}], [{"id":"x","cost":0,"value":-1}],
            [{"id":"x","cost":True,"value":1}], [{"id":"x","cost":1,"value":True}],
            [{"id":"x","cost":0}], [{"id":"x","cost":0,"value":1,"extra":0}],
            [{"id":"","cost":0,"value":1}], [{"id":"x"*129,"cost":0,"value":1}],
            [{"id":"bad\x01","cost":0,"value":1}],
            [{"id":"bad\u0085","cost":0,"value":1}],
            [{"id":"<"*125 + f"{i:03d}","cost":0,"value":1} for i in range(128)],
            [{"id":"same","cost":1,"value":1},{"id":"same","cost":2,"value":2}],
        )]
        for d in bad: both(d,reject=True)
    print(f"PASS exact Lab budget fixture + no-free, {len(cases)} exhaustive oracle cases, 2 exact maximum cap cases, {len(bad)} whole-result refusals, both DSL formats")


if __name__ == "__main__":
    main()
