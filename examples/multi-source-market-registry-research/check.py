"""Independent saved-capture market registry oracle; no network, no real listings."""
from __future__ import annotations
import argparse
from copy import deepcopy
import hashlib
import json
from pathlib import Path
import random
import subprocess
import tempfile

HERE=Path(__file__).resolve().parent
def sha(raw):return hashlib.sha256(raw).hexdigest()
def load(path):return json.loads(path.read_bytes())

def expected(d):
    before=[r for r in d["observations"] if r["at"]==d["before_at"]]
    current=[r for r in d["observations"] if r["at"]==d["current_at"]]
    pair=lambda r:(r["source"],r["id"])
    a={pair(r):r for r in before};b={pair(r):r for r in current}
    removed={pair(r) for r in d["removals"]}
    coverage={r["scope"]:r["complete"] for r in d["coverage"]}
    sources=d["sources"]
    def entities(rows):
        return [min([r for r in rows if r["id"]==k],key=lambda r:r["source"])
                for k in sorted({r["id"] for r in rows})]
    def agreement(rows):
        out=[]
        for k in dict.fromkeys(r["id"] for r in rows):
            rs=[r for r in rows if r["id"]==k];known=[s for s in sources if any(r["source"]==s for r in rs)]
            status="insufficient" if len(known)<2 else "agrees" if len({r["price_minor"] for r in rs})==1 else "disagrees"
            out.append(dict(key=k,status=status,known_sources=known,null_sources=[],missing_field_sources=[],not_supplied_sources=[s for s in sources if s not in known]))
        return out
    prior=entities(before);observed=entities(current)
    new=[r for r in observed if r["id"] not in {x["id"] for x in prior}]
    presence=[]
    for s,k in sorted(a.keys()|b.keys()):
        if (s,k) in removed:continue
        state=("observed" if (s,k) in a else "new") if (s,k) in b else "not_observed_in_complete_scope" if coverage[s] else "unverified"
        presence.append(dict(scope=s,key=k,state=state))
    retained=[r for r in before if pair(r) not in b and pair(r) not in removed]
    paired=[dict(id=r["id"],source=r["source"],before_price_minor=r["price_minor"],
                 after_price_minor=b[pair(r)]["price_minor"]) for r in before if pair(r) in b]
    changed=[r for r in paired if r["before_price_minor"]!=r["after_price_minor"]]
    deltas=[dict(ordinal=i,model="after_minus_before",score=str(r["after_price_minor"]-r["before_price_minor"])) for i,r in enumerate(changed)]
    reference=[]
    for k in dict.fromkeys(r["cohort"] for r in prior):
        prices=sorted(r["price_minor"] for r in prior if r["cohort"]==k);n=len(prices)
        reference.append(dict(cohort=k,reference_count=n,q1=prices[(25*n+99)//100-1],q3=prices[(75*n+99)//100-1]))
    eligible={r["cohort"]:r for r in reference if r["reference_count"]>=4}
    reviewed=[];unbenchmarked=[]
    for row in observed:
        if row["cohort"] not in eligible:
            unbenchmarked.append(row);continue
        r=eligible[row["cohort"]];q1,q3=r["q1"],r["q3"]
        low=2*q1-3*(q3-q1);high=2*q3+3*(q3-q1);price=2*row["price_minor"]
        classification="below_reference_band" if price<low else "above_reference_band" if price>high else "inside_reference_band"
        reviewed.append(dict(id=row["id"],source=row["source"],cohort=row["cohort"],price_minor=row["price_minor"],reference_count=r["reference_count"],q1=q1,q3=q3,low_fence_times_2=low,high_fence_times_2=high,classification=classification))
    return dict(before_at=d["before_at"],current_at=d["current_at"],prior_entities=prior,current_entities=observed,new_entities=new,prior_source_agreement=agreement(before),current_source_agreement=agreement(current),presence_without_explicit_removal=presence,explicit_removal_evidence=d["removals"],next_registry=retained+current,paired_prices=paired,changed_prices=changed,price_delta_scores=deltas,comparable_reference=reference,comparable_review=reviewed,unbenchmarked=unbenchmarked)

def positive_cases(base):
    yield "fixture",base
    # First-lab walkthrough: change just one saved current source observation.
    d=deepcopy(base)
    matches=[r for r in d["observations"] if (r["id"],r["source"],r["at"])==("h1","north",20)]
    assert len(matches)==1 and matches[0]["price_minor"]==500
    matches[0]["price_minor"]=220
    old,new=expected(base),expected(d)
    assert old["price_delta_scores"][0]["score"]=="400" and new["price_delta_scores"][0]["score"]=="120"
    a=next(r for r in old["comparable_review"] if r["id"]=="h1")
    b=next(r for r in new["comparable_review"] if r["id"]=="h1")
    assert a["classification"]=="above_reference_band" and b["classification"]=="inside_reference_band"
    assert b["price_minor"]*2==b["high_fence_times_2"]==440
    for k in ("current_source_agreement","presence_without_explicit_removal","explicit_removal_evidence","comparable_reference"):
        assert old[k]==new[k]
    yield "first_lab_single_price_edit",d
    rng=random.Random(1418)
    for i in range(10):
        d=deepcopy(base);rng.shuffle(d["observations"])
        yield f"permuted-{i}",d
    d=deepcopy(base);d["observations"]=[r for r in d["observations"] if not (r["id"]=="h1" and r["source"]=="north" and r["at"]==20)]
    yield "source_switch_not_price_change",d
    d=deepcopy(base);d["observations"]=[r for r in d["observations"] if r["at"]==10]
    yield "no_current_positive_observations",d
    d=deepcopy(base);d["observations"]=[r for r in d["observations"] if r["at"]==20];d["removals"]=[]
    yield "first_capture_no_reference",d
    # Signed64-compatible exact bounds, including a reference with zero spread.
    d=deepcopy(base)
    for r in d["observations"]:
        if r["cohort"]=="village":r["price_minor"]=1000000000000 if r["at"]==10 else (1 if r["id"]=="h1" else 1000000000000)
    yield "zero_iqr_extreme_difference",d
    d=deepcopy(base)
    # Both exact fence endpoints belong inside, not outside.
    for r in d["observations"]:
        if r["at"]==20 and r["id"]=="h1":r["price_minor"]=220
        if r["at"]==20 and r["id"]=="h2":r["price_minor"]=60
    yield "inclusive_fence_endpoints",d

def negative_cases(base):
    def edit(name,fn):
        d=deepcopy(base);fn(d);return name,d
    yield edit("duplicate_same_source",lambda d:d["observations"].append(deepcopy(d["observations"][0])))
    yield edit("unknown_source",lambda d:d["observations"][0].update(source="unknown"))
    yield edit("source_cohort_conflict",lambda d:d["observations"][1].update(cohort="different"))
    yield edit("third_tick",lambda d:d["observations"][0].update(at=15))
    yield edit("null_price",lambda d:d["observations"][0].update(price_minor=None))
    yield edit("oversized_price",lambda d:d["observations"][0].update(price_minor=1000000000001))
    yield edit("zero_price",lambda d:d["observations"][0].update(price_minor=0))
    yield edit("unrecognized_extra_field",lambda d:d["observations"][0].update(extra="unexpected"))
    yield edit("coverage_roster_wrong",lambda d:d["coverage"][0].update(scope="unknown"))
    yield edit("coverage_duplicate",lambda d:d["coverage"].append(deepcopy(d["coverage"][0])))
    yield edit("removed_not_in_prior",lambda d:d["removals"][0].update(id="missing"))
    yield edit("removed_and_observed",lambda d:d["removals"][0].update(id="h1",source="north"))
    yield edit("removal_wrong_tick",lambda d:d["removals"][0].update(at=10))
    yield edit("removal_empty_evidence",lambda d:d["removals"][0].update(evidence=""))
    yield edit("nonincreasing_clock",lambda d:d.update(current_at=10))

def main():
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("cli",type=Path)
    p.add_argument("--expected-cli-sha256",required=True)
    a=p.parse_args();cli=a.cli.resolve(strict=True)
    assert sha(cli.read_bytes())==a.expected_cli_sha256
    src=HERE/"flow.loom";canonical=HERE/"flow.loom.json";base=load(HERE/"input.json")
    workspace=load(HERE/"workspace.json")
    assert set(workspace)=={"format","version","formula","inputs"}
    assert workspace["format"]=="atomloom.studio.workspace" and workspace["version"]==1
    assert workspace["formula"].encode()==src.read_bytes()
    assert workspace["inputs"].encode()==(HERE/"input.json").read_bytes()
    def cli_call(*args):
        return subprocess.run([str(cli),*map(str,args)],capture_output=True,timeout=30)
    compiled=cli_call("compile-text",src)
    assert compiled.returncode==0 and not compiled.stderr and compiled.stdout==canonical.read_bytes(),compiled.stderr
    ct=cli_call("contract-text",src);cj=cli_call("contract",canonical)
    assert ct.returncode==cj.returncode==0 and not ct.stderr and not cj.stderr
    assert ct.stdout==cj.stdout==(HERE/"contract.json").read_bytes()
    assert load(HERE/"expected.json")==expected(base)
    good=bad=0
    with tempfile.TemporaryDirectory(prefix="market-registry-formula-proof-") as td:
        path=Path(td)/"input.json"
        for name,d in positive_cases(base):
            path.write_text(json.dumps(d,ensure_ascii=False,separators=(",",":")))
            x=cli_call("run-text",src,"--input",path);y=cli_call("run",canonical,"--input",path)
            assert x.returncode==y.returncode==0,(name,x.stderr,y.stderr)
            assert not x.stderr and not y.stderr and x.stdout==y.stdout,name
            assert json.loads(x.stdout)==expected(d),name
            good+=1
        for name,d in negative_cases(base):
            path.write_text(json.dumps(d,ensure_ascii=False,separators=(",",":")))
            x=cli_call("run-text",src,"--input",path);y=cli_call("run",canonical,"--input",path)
            assert x.returncode!=0 and y.returncode!=0 and not x.stdout and not y.stdout,(name,x.returncode,y.returncode)
            bad+=1
    print(f"PASS {good} exact independent cases, {bad} refusals, both DSL forms; editable Workspace exact bytes")

if __name__=="__main__":
    main()
