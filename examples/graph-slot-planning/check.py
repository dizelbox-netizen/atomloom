"""Independent finish-event scan oracle for synthetic project plans."""
import json
from pathlib import Path
import random
import subprocess
import sys
from tempfile import TemporaryDirectory

ROOT = Path(__file__).resolve().parent
HI = 2**63 - 1


def fixture(nodes, edges, slots):
    return {"nodes": [{"id": name, "duration": wait} for name, wait in nodes],
            "edges": [{"from": a, "to": b} for a, b in edges], "slots": slots}


SAMPLE = fixture([("z", 7), ("a", 4), ("b", 4)], [], 2)


def scan(problem):
    remaining = {row["id"]: row["duration"] for row in problem["nodes"]}
    preds = {k: {e["from"] for e in problem["edges"] if e["to"] == k} for k in remaining}
    done = set()
    busy = {}
    rows = []
    tick = peak = 0
    while remaining or busy:
        for slot, (node, end) in list(busy.items()):
            if end == tick:
                done.add(node)
                del busy[slot]
        available = [s for s in range(1, problem["slots"]+1) if s not in busy]
        ready = sorted(n for n in remaining if preds[n] <= done)
        for slot, node in zip(available, ready):
            finish = tick + remaining.pop(node)
            rows.append({"id": node, "slot": slot, "start": tick, "end": finish})
            busy[slot] = (node, finish)
        peak = max(peak, len(busy))
        if busy:
            tick = min(end for _, end in busy.values())
        else:
            assert not remaining
    # Independent DAG bound, using the finished order instead of Go batches.
    completion_path = {}
    durations = {row["id"]: row["duration"] for row in problem["nodes"]}
    for row in rows:
        name = row["id"]
        completion_path[name] = durations[name] + max((completion_path[p] for p in preds[name]), default=0)
    return {"intervals": rows, "makespan": tick, "peak": peak}, max(completion_path.values(), default=0)


def validate_slots(problem, rows):
    lookup = {r["id"]: r for r in rows}
    duration = {v["id"]:v["duration"] for v in problem["nodes"]}
    assert lookup.keys() == duration.keys() and len(lookup) == len(rows)
    for row in rows:
        assert 1 <= row["slot"] <= problem["slots"]
        assert row["start"] >= 0 and row["end"] - row["start"] == duration[row["id"]]
    for edge in problem["edges"]:
        assert lookup[edge["from"]]["end"] <= lookup[edge["to"]]["start"]
    for row in rows:
        for other in rows:
            if row is not other and row["slot"] == other["slot"]:
                assert max(row["start"],other["start"]) >= min(row["end"],other["end"])


def verify(cli):
    assert json.loads((ROOT / "input.json").read_bytes()) == SAMPLE
    fixed = json.loads((ROOT / "expected.json").read_bytes())
    assert fixed["schedule"] == scan(SAMPLE)[0] and fixed["critical_path"] == {"duration": 7, "nodes": ["z"]}
    witness = [{"id":"z","slot":1,"start":0,"end":7}, {"id":"a","slot":2,"start":0,"end":4},
               {"id":"b","slot":2,"start":4,"end":8}]
    validate_slots(SAMPLE,witness)
    assert max(r["end"] for r in witness) == 8 < fixed["schedule"]["makespan"] == 11
    with TemporaryDirectory(prefix="atomloom-slot-planning-") as tmp:
        req = Path(tmp) / "input.json"
        source, portable = ROOT / "flow.loom", ROOT / "flow.loom.json"

        def run(*args):
            return subprocess.run([cli, *args], cwd=tmp, capture_output=True, timeout=10)

        compiled=run("compile-text", source)
        assert compiled.returncode == 0 and compiled.stdout==portable.read_bytes()

        def check(problem, valid=True):
            req.write_text(json.dumps(problem), encoding="utf-8")
            a=run("run-text",source,"--input",req)
            b=run("run",portable,"--input",req)
            if not valid:
                assert a.returncode == b.returncode == 1 and not a.stdout and not b.stdout
                return None
            assert a.returncode == b.returncode == 0 and a.stdout == b.stdout, (a.stderr,b.stderr)
            got=json.loads(a.stdout)
            expected,bound=scan(problem)
            assert got["schedule"]==expected and got["critical_path"]["duration"]==bound,(got,expected)
            validate_slots(problem,got["schedule"]["intervals"])
            return got

        assert check(SAMPLE)==fixed
        nodes=[("beta",5),("delta",1),("alpha",2),("gamma",2)]
        edges=[("alpha","gamma"),("gamma","delta")]
        s=check(fixture(nodes,edges,2))["schedule"]
        assert s["makespan"]==5 and s["intervals"][2]=={"id":"gamma","slot":1,"start":2,"end":4}
        nodes=[("z",2),("y",1),("b",2),("a",2),("m",1)]
        edges=[("b","y"),("a","z"),("b","m")]
        simultaneous=check(fixture(nodes,edges,2))
        assert simultaneous==check(fixture(nodes[::-1],edges[::-1],2))
        assert [x["id"] for x in simultaneous["schedule"]["intervals"]]==["a","b","m","y","z"]
        for slots in [1, 2, 8, 1024]:
            check(fixture(nodes,edges,slots))
        check(fixture([("a",HI),("b",HI)],[],2))
        check(fixture([],[],1))
        check(fixture([(f"job{i:04}",1) for i in range(128)],[],1024))
        rng=random.Random(421)
        for _ in range(8):
            nodes=[(f"task{i}",rng.randint(1,19)) for i in range(8)]
            edges=[(a[0],b[0]) for i,a in enumerate(nodes) for b in nodes[i+1:] if rng.randrange(3)==0]
            rng.shuffle(nodes)
            rng.shuffle(edges)
            check(fixture(nodes,edges,rng.randint(1,6)))
        for problem in [fixture([("a",HI),("b",1)],[],1),fixture([("a",HI),("b",1)],[("a","b")],2),
                        fixture([("a",1),("b",2)],[("a","b"),("b","a")],2),
                        fixture([("a",0)],[],1),fixture([("a",1)],[],1025),
                        fixture([(f"job{i:04}",1) for i in range(1025)],[],1)]:
            check(problem,False)
    print("Stock text/portable exact list schedule; independent scan, signed limits, 11 heuristic vs feasible 8.")


if __name__ == "__main__":
    if len(sys.argv) != 2 or not Path(sys.argv[1]).is_absolute():
        raise SystemExit("usage: check.py /absolute/path/to/atomloom")
    verify(Path(sys.argv[1]).resolve(strict=True))
