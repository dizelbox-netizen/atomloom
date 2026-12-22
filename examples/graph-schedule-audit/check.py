"""Independent pair, precedence and peak oracle for exact local plans."""
from itertools import combinations
import json
from pathlib import Path
import random
import subprocess
import sys
from tempfile import TemporaryDirectory

HERE = Path(__file__).resolve().parent
HI = 2**63 - 1


def problem(nodes, edges, slots, intervals):
    return {"nodes": [{"id": k, "duration": n} for k, n in nodes],
            "edges": [{"from": a, "to": b} for a, b in edges], "slots": slots,
            "intervals": [{"id": k, "slot": slot, "start": lo, "end": hi} for k, slot, lo, hi in intervals]}


SAMPLE = problem([("z",7),("b",4),("a",4)], [], 2, [("z",1,0,7),("a",2,0,4),("b",2,4,8)])


def audit(case):
    supplied = case["intervals"]
    by_id = {row["id"]:row for row in supplied}
    duration = sum(by_id[n["id"]]["end"]-by_id[n["id"]]["start"] != n["duration"] for n in case["nodes"])
    precedence = sum(by_id[e["from"]]["end"] > by_id[e["to"]]["start"] for e in case["edges"])
    collision = sum(a["slot"]==b["slot"] and max(a["start"],b["start"]) < min(a["end"],b["end"])
                    for a,b in combinations(supplied,2))
    peak = max((sum(row["start"] <= t["start"] < row["end"] for row in supplied) for t in supplied), default=0)
    exceeded = peak>case["slots"]
    return {"feasible": duration==precedence==collision==0 and not exceeded,
            "makespan": max((row["end"] for row in supplied),default=0),"peak":peak,
            "duration_mismatches":duration,"precedence_violations":precedence,
            "slot_overlap_pairs":collision,"capacity_exceeded":exceeded}


def verify(cli):
    assert json.loads((HERE/"input.json").read_bytes()) == SAMPLE
    expected = json.loads((HERE/"expected.json").read_bytes())
    assert expected["proposed"] == audit(SAMPLE)
    assert expected["lexical_baseline"] == audit(dict(SAMPLE, intervals=[
        {"id":"a","slot":1,"start":0,"end":4},
        {"id":"b","slot":2,"start":0,"end":4},
        {"id":"z","slot":1,"start":4,"end":11},
    ]))
    with TemporaryDirectory(prefix="atomloom-schedule-audit-") as tmp:
        req=Path(tmp)/"input.json"
        source,portable=HERE/"flow.loom",HERE/"flow.loom.json"
        def run(*args):
            return subprocess.run([cli,*args],cwd=tmp,capture_output=True,timeout=10)
        build=run("compile-text",source)
        assert build.returncode==0 and build.stdout==portable.read_bytes()

        def check(case,good=True):
            req.write_text(json.dumps(case),encoding="utf-8")
            a,b=run("run-text",source,"--input",req),run("run",portable,"--input",req)
            if not good:
                assert a.returncode==b.returncode==1 and not a.stdout and not b.stdout
                return None
            assert a.returncode==b.returncode==0 and a.stdout==b.stdout,(a.stderr,b.stderr)
            decoded=json.loads(a.stdout)
            assert decoded["proposed"]==audit(case),decoded
            assert decoded["lexical_baseline"]["feasible"],decoded
            return decoded

        assert check(SAMPLE)==expected
        # The comparator also builds a baseline. The checker alone can still
        # accept an exactly representable alternative if that heuristic overflows.
        huge = problem([("a",1),("b",1),("z",HI)],[],2,
                       [("a",2,0,1),("b",2,1,2),("z",1,0,HI)])
        check(huge,False)
        direct = Path(tmp)/"proposed-only.loom"
        direct.write_text("loom 1; formula proposed_only; input nodes:records;"
                          "input edges:records; input slots:int64; input intervals:records;"
                          "let check=graph.check_schedule_int@1.0.0(nodes=$inputs.nodes,edges=$inputs.edges,"
                          "slots=$inputs.slots,intervals=$inputs.intervals); output proposed=$steps.check;",
                          encoding="utf-8")
        r = run("run-text",direct,"--input",req)
        assert r.returncode==0 and json.loads(r.stdout)=={"proposed":audit(huge)}
        reversed_times=problem([("a",4),("b",4),("z",7)],[("a","b")],2,
                               [("z",1,0,7),("b",2,0,4),("a",2,4,8)])
        mismatched=check(reversed_times)["proposed"]
        assert mismatched["precedence_violations"]==1 and mismatched["slot_overlap_pairs"]==0
        same_slot=problem([("a",4),("b",4),("z",7)],[],2,
                          [("a",1,0,4),("b",1,2,6),("z",2,6,13)])
        detailed=check(same_slot)["proposed"]
        assert detailed["slot_overlap_pairs"]==1 and detailed["peak"]==2 and not detailed["capacity_exceeded"]
        check(problem([("a",4),("b",4),("z",7)],[],2,[("a",1,0,3),("b",1,1,5),("z",2,0,7)]))
        check(problem([("max",HI),("end",1)],[],2,[("max",1,0,HI),("end",2,HI-1,HI)]))
        check(problem([],[],1,[]))
        # Detach row order from mathematical feasibility.
        assert check(dict(SAMPLE,intervals=SAMPLE["intervals"][::-1]))==expected
        rng=random.Random(492)
        for _ in range(10):
            nodes=[(f"t{i}",rng.randint(1,7)) for i in range(7)]
            edges=[(a,b) for (a,_),(b,_) in combinations(nodes,2) if rng.randrange(5)==0]
            v=[(name,rng.randrange(1,4),start,start+n+(i%2))
               for i,(name,n) in enumerate(nodes) for start in [rng.randrange(0,8)]]
            check(problem(nodes,edges,3,v))
        for case in [
            dict(SAMPLE,intervals=[SAMPLE["intervals"][0]]*3),
            dict(SAMPLE,intervals=SAMPLE["intervals"][:2]),
            dict(SAMPLE,edges=[{"from":"a","to":"b"},{"from":"b","to":"a"}]),
            problem([("a",1)],[],1,[("a",2,0,1)]),
            problem([("a",1)],[],1,[("a",1,-(2**63),1)]),
            problem([("a",1)],[],1,[("a",1,1,1)]),
        ]:
            check(case,False)
    print("Stock text/portable: plan 11 and feasible 8 pass; distinct precedence, collision and capacity counts.")


if __name__ == "__main__":
    if len(sys.argv)!=2 or not Path(sys.argv[1]).is_absolute():
        raise SystemExit("usage: check.py /absolute/path/to/atomloom")
    verify(Path(sys.argv[1]).resolve(strict=True))
