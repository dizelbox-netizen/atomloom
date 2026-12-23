"""One chronological research-phase formula; separate synthetic holdout after freeze."""
import argparse
from copy import deepcopy
from fractions import Fraction
from hashlib import sha256
from itertools import combinations, product
from math import comb
from pathlib import Path
import json
import subprocess
import tempfile

HERE = Path(__file__).resolve().parent
def digest(x): return sha256(x).hexdigest()
def ratio(x): return {"numerator": str(x.numerator), "denominator": str(x.denominator)}
def oracle(data):
    # Independent direct containment and dictionary matching, no AtomLoom outputs.
    valid = [r for r in data["case_windows"] if data["phase_start"] <= r["start"] and r["label_available"] < data["phase_end"]]
    rejected = [r for r in data["case_windows"] if r not in valid]
    scores = {(r["case"],r["variant"]):r["score"] for r in data["scores"]}
    variants,case_ids = data["variants"],[r["case"] for r in valid]
    matrix=[]
    for a,b in combinations(variants,2):
        v=[(scores[c,a],scores[c,b]) for c in case_ids]
        matrix.append(dict(left_variant=a,right_variant=b,wins=sum(x>y for x,y in v),losses=sum(x<y for x,y in v),ties=sum(x==y for x,y in v),missing=0))
    regret=[]
    for c in case_ids:
        best=max(scores[c,v] for v in variants)
        for v in variants:
            value=scores[c,v]
            regret.append(dict(case=c,variant=v,best=best,score=value,regret=str(best-value)))
    paired=[dict(case=c,left=scores[c,data["baseline"]],right=scores[c,data["candidate"]]) for c in case_ids]
    ds=[p["right"]-p["left"] for p in paired]; pos=sum(x>0 for x in ds);neg=sum(x<0 for x in ds);ties=ds.count(0);n=pos+neg
    p=min(Fraction(1),Fraction(2*sum(comb(n,i) for i in range(min(pos,neg)+1)),2**n)) if n else None
    signs=dict(row_count=len(ds),right_greater=pos,right_less=neg,ties=ties,non_tied=n,two_sided_probability=ratio(p) if p is not None else None)
    magnitudes=[abs(x) for x in ds if x]
    extreme=sum(abs(sum(s*m for s,m in zip(sgn,magnitudes)))>=abs(sum(ds)) for sgn in product([-1,1],repeat=n))
    swap=dict(nonzero=n,zeros=ties,observed_sum=str(sum(ds)),assignments=2**n,extreme_assignments=extreme,two_sided_p=ratio(Fraction(extreme,2**n)))
    return dict(embargo_end=data["previous_end"]+data["embargo_ticks"],admitted_cases=valid,excluded_cases=rejected,retained_count=len(valid),matrix=matrix,regret=regret,paired=paired,signs=signs,swap=swap)
def strict_winner(matrix,variants,baseline):
    # Select from validation only; require a strict direct majority versus every rival.
    wins={v:set() for v in variants}
    for x in matrix:
        if x["missing"]:raise ValueError("incomplete comparison")
        if x["wins"]>x["losses"]:wins[x["left_variant"]].add(x["right_variant"])
        if x["losses"]>x["wins"]:wins[x["right_variant"]].add(x["left_variant"])
    choices=[v for v in variants if v!=baseline and len(wins[v])==len(variants)-1]
    return choices[0] if len(choices)==1 else None

def main():
    parser=argparse.ArgumentParser(description=__doc__)
    parser.add_argument("cli",type=Path)
    parser.add_argument("--expected-cli-sha256",required=True)
    args=parser.parse_args();binary=args.cli.resolve(strict=True)
    assert digest(binary.read_bytes())==args.expected_cli_sha256
    text=HERE/"flow.loom"; portable=HERE/"flow.loom.json"
    def call(path,refuse=False):
        results=[]
        for cmd,src in (("run-text",text),("run",portable)):
            run=subprocess.run([str(binary),cmd,str(src),"--input",str(path)],capture_output=True,timeout=30)
            if refuse:assert run.returncode and not run.stdout,(cmd,run.stdout,run.stderr)
            else:
                assert not run.returncode and not run.stderr,(cmd,run.stderr)
                results.append(run.stdout)
        if not refuse:
            assert results[0]==results[1]
            return json.loads(results[0])
    with tempfile.TemporaryDirectory(prefix="atomloom-embargo-evidence-") as td:
        tmp=Path(td)
        validation=(HERE/"validation.json").read_bytes()
        v=json.loads(validation)
        got=call(HERE/"validation.json")
        assert got==oracle(v)==json.loads((HERE/"validation-expected.json").read_text())
        winner=strict_winner(got["matrix"],v["variants"],v["baseline"])
        assert winner=="stable"
        tied_data=deepcopy(v)
        for row in tied_data["scores"]:row["score"]=0
        tied_path=tmp/"tied-validation.json";tied_path.write_text(json.dumps(tied_data))
        tied=call(tied_path);assert tied==oracle(tied_data)
        assert strict_winner(tied["matrix"],v["variants"],v["baseline"]) is None
        workspace=json.loads((HERE/"Validation-Workspace.json").read_text())
        assert workspace["formula"].encode()==text.read_bytes() and workspace["inputs"].encode()==validation
        # Commit selection with source and validation evidence before reading holdout.
        frozen={"profile":"fictional_embargoed_scores_v1","formula_text_sha256":digest(text.read_bytes()),
                "formula_json_sha256":digest(portable.read_bytes()),"validation_sha256":digest(validation),
                "validation_result_sha256":digest(json.dumps(got,sort_keys=True,separators=(",",":")).encode()),
                "baseline":v["baseline"],"candidate":winner,"validation_end":v["phase_end"],"holdout_embargo_ticks":3}
        target=tmp/"freeze.json";target.write_text(json.dumps(frozen,sort_keys=True,separators=(",",":")))
        fixed_pin=digest(target.read_bytes())
        # The holdout fixture is publicly visible; this order is a reproducible protocol
        # demonstration, not proof of truly blind data or reviewer independence.
        h=json.loads((HERE/"holdout.json").read_bytes());fixed=json.loads(target.read_bytes())
        assert digest(target.read_bytes())==fixed_pin and fixed==frozen
        assert h["baseline"]==fixed["baseline"] and h["candidate"]==fixed["candidate"] and h["variants"]==[fixed["baseline"],fixed["candidate"]]
        assert h["previous_end"]==fixed["validation_end"] and h["embargo_ticks"]==fixed["holdout_embargo_ticks"]
        assert h["phase_start"]>=fixed["validation_end"]+fixed["holdout_embargo_ticks"]
        assert {x["case"] for x in v["case_windows"]}.isdisjoint({x["case"] for x in h["case_windows"]})
        assert digest(text.read_bytes())==fixed["formula_text_sha256"] and digest(portable.read_bytes())==fixed["formula_json_sha256"]
        report=call(HERE/"holdout.json")
        assert report==oracle(h)==json.loads((HERE/"holdout-expected.json").read_text())
        assert report["signs"]["right_greater"]==report["signs"]["right_less"]==report["signs"]["ties"]==1 and report["swap"]["observed_sum"]=="-1"
        # Input score order is irrelevant; case roster order is explicit and retained.
        for data in (v,h):
            changed=deepcopy(data);changed["scores"].reverse()
            f=tmp/"input.json";f.write_text(json.dumps(changed))
            assert call(f)==oracle(changed)
        # A two-case wide holdout exercises exact difference beyond signed64.
        wide=deepcopy(h)
        wide["scores"]=[dict(x,score=((-2**63 if x["variant"]=="baseline" else 2**63-1) if x["case"]=="h1" else x["score"])) for x in wide["scores"]]
        f=tmp/"input.json";f.write_text(json.dumps(wide))
        assert call(f)==oracle(wide)
        defects=[]
        def mutate(change):
            invalid=deepcopy(v);change(invalid);defects.append(invalid)
        mutate(lambda d:d.update(phase_start=1))
        mutate(lambda d:d.update(embargo_ticks=0))
        mutate(lambda d:d.update(previous_end=2**63-1))
        mutate(lambda d:d.update(phase_end=d["phase_start"]))
        mutate(lambda d:d["case_windows"].append(deepcopy(d["case_windows"][0])))
        mutate(lambda d:d["case_windows"][0].update(end=d["case_windows"][0]["start"]))
        mutate(lambda d:d["case_windows"][0].update(feature_available=0))
        mutate(lambda d:d["case_windows"][0].update(label_available=1))
        mutate(lambda d:d["scores"].pop())
        mutate(lambda d:d["scores"].append(deepcopy(d["scores"][0])))
        mutate(lambda d:d["scores"].append(dict(case="unknown",variant="stable",score=1)))
        mutate(lambda d:d.update(candidate=d["baseline"]))
        mutate(lambda d:d.update(phase_start=19))
        for bad in defects:
            f.write_text(json.dumps(bad));call(f,refuse=True)
    print("PASS validation stable 4/4 vs baseline and 3/4 vs fragile; tie abstains; explicit source+validation freeze before holdout read; holdout 1 win/1 loss/1 tie, sum -1; exact both DSL, score-order invariance, widened arithmetic and",len(defects),"refusals")

if __name__=="__main__": main()
