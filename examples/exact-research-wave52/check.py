"""Independent direct enumeration for seven pure Wave52 atoms (no sources)."""
from fractions import Fraction as F
from itertools import permutations, combinations, product, accumulate
from collections import defaultdict
from pathlib import Path
import json, random, subprocess, sys, tempfile

NAMES = ["time.match_event_ticks_minimum_total_lag_int",
         "optimization.minimum_maximum_lateness_release_int",
         "metrics.circular_shift_association_exact_int",
         "metrics.stratified_assignment_randomization_exact_int",
         "metrics.group_binary_error_rate_gaps_int",
         "metrics.stratified_pair_auc_exact_int",
         "metrics.online_fixed_expert_regret_int"]
PORTS = [dict(expected="array", observed="array", max_lag="int64"), dict(jobs="records"),
         dict(left="array", right="array"), dict(rows="records"), dict(rows="records"),
         dict(rows="records"), dict(losses="array", chosen="array")]
def rat(x):
    x=F(x);return dict(numerator=str(x.numerator),denominator=str(x.denominator))
def match(expected, observed, max_lag):
    # Enumerate complete edit paths, not the implementation's DP. Rank
    # complete paths by cardinality, absolute lag, and the action string
    # (0=match,1=skip observed,2=skip expected).
    outcomes=[]
    def visit(i,j,path,pairs):
        if i==len(expected) or j==len(observed):
            outcomes.append((-len(pairs),sum(abs(expected[x]-observed[y]) for x,y in pairs),path,pairs))
            return
        if abs(expected[i]-observed[j])<=max_lag:
            visit(i+1,j+1,path+"0",pairs+[(i,j)])
        visit(i,j+1,path+"1",pairs);visit(i+1,j,path+"2",pairs)
    visit(0,0,"",[])
    n,c,_,pairs=min(outcomes)
    return dict(count=-n,total_absolute_lag=str(c),pairs=[dict(expected_ordinal=x,observed_ordinal=y,expected=expected[x],observed=observed[y]) for x,y in pairs])
def lateness(jobs):
    def schedule(order):
        result=[];end=None;cost=None
        for i in order:
            j=jobs[i];start=j["release"] if end is None else max(end,j["release"])
            end=start+j["duration"];l=end-j["due"];cost=l if cost is None else max(cost,l)
            result.append(dict(job_ordinal=i,start=str(start),finish=str(end)))
        return cost,order,result
    cost,_,result=min(map(schedule,permutations(range(len(jobs)))))
    return dict(maximum_lateness=str(cost),schedule=result)
def shift(left,right):
    n=len(left);ma=F(sum(left),n);mb=F(sum(right),n)
    # Compute covariance via rational centered products and rescale.
    vals=[int(n*sum((x-ma)*(y-mb) for x,y in zip(left,right[k:]+right[:k]))) for k in range(n)]
    tail=sum(abs(v)>=abs(vals[0]) for v in vals)
    return dict(centered_cross_products=list(map(str,vals)),at_least_observed=tail,enumerated=n,fraction=rat(F(tail,n)))
def randomization(rows):
    grouped=defaultdict(list)
    for r in rows:grouped[r["block"]].append(r)
    observed=0;distributions=[]
    for block in grouped.values():
        ts=[r["value"] for r in block if r["treated"]];cs=[r["value"] for r in block if not r["treated"]]
        observed+=F(sum(ts),len(ts))-F(sum(cs),len(cs))
        values=[r["value"] for r in block];dist=[]
        for selected in combinations(range(len(values)),len(ts)):
            a=[v for i,v in enumerate(values) if i in selected];b=[v for i,v in enumerate(values) if i not in selected]
            dist.append(F(sum(a),len(a))-F(sum(b),len(b)))
        distributions.append(dist)
    vals=list(map(sum,product(*distributions)));tail=sum(abs(v)>=abs(observed) for v in vals)
    return dict(observed_sum_block_contrasts=rat(observed),enumerated=len(vals),at_least_observed=tail,fraction=rat(F(tail,len(vals))))
def gaps(rows):
    grouped=defaultdict(list)
    for r in rows:grouped[r["group"]].append(r)
    result=[];tr=[];fr=[]
    for g,rs in sorted(grouped.items()):
        actual=[r["predicted"] for r in rs if r["actual"]];negative=[r["predicted"] for r in rs if not r["actual"]]
        t=F(sum(actual),len(actual)) if actual else None
        f=F(sum(negative),len(negative)) if negative else None
        tr.append(t);fr.append(f)
        result.append(dict(group=g,tp=sum(actual),fp=sum(negative),tn=len(negative)-sum(negative),fn=len(actual)-sum(actual),tpr=None if t is None else rat(t),fpr=None if f is None else rat(f)))
    gap=lambda x: None if None in x else rat(max(x)-min(x))
    return dict(groups=result,tpr_gap=gap(tr),fpr_gap=gap(fr))
def auc(rows):
    grouped=defaultdict(list)
    for r in rows:grouped[r["stratum"]].append(r)
    result=[];p=c=0
    for name,rs in sorted(grouped.items()):
        vals=[F(a["score"]>b["score"])+F(a["score"]==b["score"],2) for a in rs for b in rs if a["positive"] and not b["positive"]]
        n,k=len(vals),int(2*sum(vals));p+=n;c+=k
        result.append(dict(stratum=name,pairs=n,double_credit=k,auc=rat(F(k,2*n)) if n else None))
    return dict(within_stratum_pairs=p,double_credit=c,auc=rat(F(c,2*p)),strata=result)
def regret(losses, chosen):
    result=[]
    for k in range(1,len(losses)+1):
        a=sum(x[i] for x,i in zip(losses[:k],chosen[:k]))
        totals=list(map(sum,zip(*losses[:k])));j=min(range(len(totals)),key=totals.__getitem__)
        result.append(dict(round=k-1,chosen_loss=str(a),best_fixed_ordinal=j,best_fixed_loss=str(totals[j]),regret=str(a-totals[j])))
    return dict(prefix=result)

ORACLES=[match,lateness,shift,randomization,gaps,auc,regret]
LO,HI=-(1<<63),(1<<63)-1
ROOT=Path(__file__).resolve().parent
data=json.loads((ROOT/"input.json").read_bytes())
samples=[dict(expected=data["expected"],observed=data["observed"],max_lag=data["max_lag"]),dict(jobs=data["jobs"]),dict(left=data["left"],right=data["right"]),dict(rows=data["assignments"]),dict(rows=data["classifications"]),dict(rows=data["scores"]),dict(losses=data["losses"],chosen=data["chosen"])]
def vectors():
    rng=random.Random(52004)
    for i,s in enumerate(samples):yield i,s
    yield 0,dict(expected=[LO,-1,HI],observed=[LO,0,HI],max_lag=HI)
    yield 1,dict(jobs=[dict(release=LO,duration=HI,due=LO),dict(release=HI,duration=HI,due=HI)])
    yield 2,dict(left=[LO,HI,0,HI],right=[HI,HI,LO,0])
    yield 3,dict(rows=[dict(block=g,value=x,treated=t) for g,vals in [("A",[(LO,True),(HI,True),(0,False)]),("B",[(HI,False),(0,True),(LO,False),(1,True)])] for x,t in vals])
    yield 4,dict(rows=[dict(group="А",actual=True,predicted=True),dict(group="B",actual=False,predicted=True)])
    yield 5,dict(rows=[dict(stratum="A",positive=True,score=LO),dict(stratum="B",positive=True,score=HI),dict(stratum="B",positive=False,score=HI)])
    yield 6,dict(losses=[[0,HI],[HI,0],[HI,HI]],chosen=[0,1,0])
    for _ in range(12):
        a=sorted(rng.choices(range(-5,6),k=rng.randrange(1,5)));b=sorted(rng.choices(range(-5,6),k=rng.randrange(1,5)))
        yield 0,dict(expected=a,observed=b,max_lag=rng.randrange(0,6))
        yield 1,dict(jobs=[dict(release=rng.randint(-5,5),duration=rng.randint(1,6),due=rng.randint(-5,10)) for i in range(rng.randint(1,6))])
        n=rng.randint(2,10);a=rng.choices([LO,HI,0,3,-3],k=n);b=rng.choices([LO,HI,0,2,-2],k=n)
        yield 2,dict(left=a,right=b)
        yield 2,dict(left=a,right=b[1:]+b[:1])
        rs=[dict(block=g,value=rng.choice([LO,HI,0,-5,8]),treated=(i<k)) for g,n,k in [("a",3,2),("b",4,1),("c",2,1)] for i in range(n)]
        rng.shuffle(rs);yield 3,dict(rows=rs)
        rs=[dict(group=g,actual=rng.choice([False,True]),predicted=rng.choice([False,True])) for g in ("a","b","c") for i in range(3)]
        yield 4,dict(rows=rs)
        rs=[dict(stratum=g,positive=t,score=rng.choice([LO,HI,0,1])) for g in ("a","b") for t in (True,False,True)]
        rs.append(dict(stratum="c",positive=True,score=0));yield 5,dict(rows=rs)
        n,k=rng.randint(1,9),rng.randint(1,6)
        yield 6,dict(losses=[rng.choices([0,HI,1,9],k=k) for i in range(n)],chosen=[rng.randrange(k) for i in range(n)])
def main():
    fixture={k:f(**s) for k,f,s in zip(("alignment","schedule","shift","assignment","error_gaps","auc","regret"),ORACLES,samples)}
    assert fixture==json.loads((ROOT/"expected.json").read_bytes()),"fixture disagrees with independent oracle"
    cases=list(vectors())
    if len(sys.argv)==2 and sys.argv[1]=="--oracle-only":
        for i,inp in cases: ORACLES[i](**inp)
        print(f"{len(cases)} independent oracle vectors + fixture; no native execution")
        return
    cli=Path(sys.argv[1]).resolve(strict=True)
    with tempfile.TemporaryDirectory() as td:
        p=Path(td);j=p/"f.json";t=p/"f.loom";q=p/"input.json"
        for i,inp in cases:
            op=NAMES[i]+"@1.0.0";ps=PORTS[i]
            j.write_text(json.dumps(dict(schema=1,name="probe",inputs=ps,steps=[dict(id="r",use=op,**{"with":{k:dict(ref="inputs."+k) for k in ps}})],outputs=dict(report=dict(ref="steps.r")))))
            t.write_text("loom 1;\nformula probe;\n"+"".join(f"input {k}: {v};\n" for k,v in ps.items())+f"let r = {op}("+",".join(f"{k}=$inputs.{k}" for k in ps)+");\noutput report=$steps.r;\n")
            q.write_text(json.dumps(inp));rs=[subprocess.run([cli,c,f,"--input",q],capture_output=True,timeout=30,stdin=subprocess.DEVNULL) for c,f in (("run",j),("run-text",t))]
            assert all(not r.returncode and not r.stderr for r in rs),(i,inp,[r.stderr for r in rs]);assert rs[0].stdout==rs[1].stdout
            assert json.loads(rs[0].stdout)["report"]==ORACLES[i](**inp),(i,inp,rs[0].stdout,ORACLES[i](**inp))
        for kind,f in (("run","formula.json"),("run-text","formula.loom")):
            r=subprocess.run([cli,kind,ROOT/f,"--input",ROOT/"input.json"],capture_output=True,timeout=30,stdin=subprocess.DEVNULL)
            assert not r.returncode and not r.stderr and json.loads(r.stdout)==fixture,(r.returncode,r.stderr,r.stdout)
    print(f"{len(cases)} exact oracle vectors in both DSLs + full formula fixture")
if __name__=="__main__":main()
