"""Independent discrete-capacity oracle + exact native text, JSON and Workspace proof."""
import copy,hashlib,itertools,json,random,subprocess,sys,tempfile
from pathlib import Path
cli=Path(sys.argv[1]).resolve();pin=sys.argv[2]
assert hashlib.sha256(cli.read_bytes()).hexdigest()==pin
here=Path(__file__).resolve().parent
def key(x):return x["resource"],x["tick"]
def oracle(d):
    initial={key(s):s["capacity"] for s in d["slots"]}
    assert len(initial)==len(d["slots"])
    ticks=sorted(set(t for _,t in initial))
    eligible=[t for t in ticks if all(initial.get((n["resource"],t),0)>=n["amount"] for n in d["probe_needs"])]
    windows=[]
    for _,g in itertools.groupby(enumerate(eligible),key=lambda v:v[1]-v[0]):
        ts=[t for i,t in g];windows.append(dict(start=ts[0],end=ts[-1],count=len(ts)))
    def evaluate(rows):
        remaining=dict(initial);schedule=[];bundles=[];accepted=[]
        for q in rows:
            first=None
            for start in ticks:
                last=start+q["duration"]-1
                if start<q["earliest"] or last>q["latest"]:continue
                if all(remaining.get((n["resource"],t),0)>=n["amount"] for t in range(start,last+1) for n in q["needs"]):
                    first=start;break
            if first is None:
                schedule.append(dict(id=q["id"],status="unplaced",start=None,end=None));continue
            last=first+q["duration"]-1
            schedule.append(dict(id=q["id"],status="placed",start=first,end=last))
            needs={n["resource"]:n["amount"] for n in q["needs"]}
            uses=[dict(resource=r,tick=t,amount=needs[r]) for r,t in initial if first<=t<=last and r in needs]
            assert len(uses)==len(needs)*q["duration"]
            for u in uses:remaining[key(u)]-=u["amount"];assert remaining[key(u)]>=0
            bundles.append(dict(id=q["id"],uses=uses))
            accepted.append(dict(id=q["id"],accepted=True,insufficient_uses=[]))
        cells=[];resources={}
        for (r,t),capacity in initial.items():
            used=capacity-remaining[r,t]
            cells.append(dict(resource=r,tick=t,capacity=capacity,used=str(used),slack=str(remaining[r,t]),status="within"))
            p=resources.setdefault(r,dict(resource=r,capacity_ticks=0,used_ticks=0))
            p["capacity_ticks"]+=capacity;p["used_ticks"]+=used
        return dict(schedule=schedule,bundles=bundles,all_or_none_check=accepted,capacity_cells=cells,utilization=list(resources.values()),placed_count=len(bundles),unplaced_count=len(rows)-len(bundles))
    a,b=evaluate(d["priority_a"]),evaluate(d["priority_b"])
    decision="priority_a" if a["placed_count"]>b["placed_count"] else "priority_b" if b["placed_count"]>a["placed_count"] else "abstain"
    return dict(feasible_probe_windows=windows,priority_a=a,priority_b=b,decision=decision)

def call(*args):return subprocess.run([str(cli),*map(str,args)],capture_output=True,timeout=30)
with tempfile.TemporaryDirectory(prefix="resource-priority-proof-") as tmp:
    root=Path(tmp)
    formula=here/"flow.loom";portable=here/"flow.loom.json";saved=json.loads((here/"input.json").read_text())
    c=call("compile-text",formula);assert c.returncode==0 and not c.stderr and c.stdout==portable.read_bytes(),c.stderr
    def check(d,reject=False):
        input_file=root/"input.json";input_file.write_text(json.dumps(d,ensure_ascii=False),encoding="utf8")
        a,b=call("run-text",formula,"--input",input_file),call("run",portable,"--input",input_file)
        if reject:
            assert a.returncode and b.returncode and not a.stdout and not b.stdout and a.stderr==b.stderr,(a.stdout,a.stderr,b.stderr);return None
        want=oracle(d)
        assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout and json.loads(a.stdout)==want,(a.stdout,a.stderr,b.stderr,want)
        return want
    fixed=check(saved);assert fixed==json.loads((here/"expected.json").read_text());assert fixed["decision"]=="priority_b"
    reversed_=copy.deepcopy(saved);reversed_["priority_a"],reversed_["priority_b"]=reversed_["priority_b"],reversed_["priority_a"];assert check(reversed_)["decision"]=="priority_a"
    tied=copy.deepcopy(saved);tied["priority_b"]=copy.deepcopy(tied["priority_a"]);assert check(tied)["decision"]=="abstain"
    empty=copy.deepcopy(saved);empty["slots"]=[];check(empty)
    empty=copy.deepcopy(saved);empty["priority_a"]=empty["priority_b"]=[];check(empty)
    edge=copy.deepcopy(saved);offset=2**63-4
    for s in edge["slots"]:s["tick"]+=offset
    for k in ("priority_a","priority_b"):
        for row in edge[k]:row["earliest"]+=offset;row["latest"]+=offset
    check(edge)
    rng=random.Random(1748)
    for i in range(12):
        slots=[dict(resource=r,tick=t,capacity=rng.randrange(4)) for r,t in itertools.product(["cpu","ram"],range(-2,5)) if rng.randrange(5)]
        rng.shuffle(slots)
        needs=[dict(resource="cpu",amount=1),dict(resource="ram",amount=1)]
        requests=[dict(id=f"r{j}",earliest=-2,latest=rng.randrange(0,5),duration=rng.randrange(1,4),needs=[dict(resource=r,amount=rng.randrange(1,4)) for r in ["cpu","ram"]]) for j in range(5)]
        other=requests[:];rng.shuffle(other)
        check(dict(slots=slots,probe_needs=needs,priority_a=requests,priority_b=other))
    invalid=[]
    mismatch=copy.deepcopy(saved);mismatch["priority_b"][0]["duration"]+=1;invalid.append(mismatch)
    missing=copy.deepcopy(saved);missing["priority_b"].pop();invalid.append(missing)
    dup=copy.deepcopy(saved);dup["priority_a"].append(dup["priority_a"][0]);dup["priority_b"].append(dup["priority_a"][0]);invalid.append(dup)
    dup=copy.deepcopy(saved);dup["slots"].append(dup["slots"][0]);invalid.append(dup)
    wrong=copy.deepcopy(saved);wrong["slots"][0]["capacity"]=-1;invalid.append(wrong)
    wrong=copy.deepcopy(saved);wrong["priority_a"][0]["needs"][0]["amount"]=0;wrong["priority_b"][2]["needs"][0]["amount"]=0;invalid.append(wrong)
    overflow=copy.deepcopy(saved);overflow["slots"][0]["capacity"]=2**63-1;invalid.append(overflow)
    for d in invalid:check(d,True)
    workspace=here/"AtomLoom-Resource-Priority-Lab-Workspace.json";raw=workspace.read_bytes();w=json.loads(raw);assert w["formula"].encode()==formula.read_bytes() and w["inputs"].encode()==(here/"input.json").read_bytes()
    workspace_pin=hashlib.sha256(raw).hexdigest()
    checked=call("check-workspace",workspace,"--expect-workspace",workspace_pin);assert checked.returncode==0 and not checked.stderr,checked.stderr
    plan=json.loads(checked.stdout)["plan_hash"]
    result=call("run-workspace",workspace,"--expect-plan",plan,"--expect-workspace",workspace_pin)
    assert result.returncode==0 and not result.stderr and json.loads(result.stdout)==fixed,(result.stdout,result.stderr)
    for args in [("check-workspace",workspace,"--expect-workspace","0"*64),("run-workspace",workspace,"--expect-plan","0"*64,"--expect-workspace",workspace_pin),("run-workspace",workspace,"--expect-plan",plan,"--expect-workspace","0"*64)]:
        p=call(*args);assert p.returncode and not p.stdout
    print("PASS 18 exact, 7 full refusals both DSL; Workspace exact source+inputs, pinned run +3 wrong-pin refusals")
    print("workspace",workspace_pin,"plan",plan,"output",hashlib.sha256(result.stdout).hexdigest())
