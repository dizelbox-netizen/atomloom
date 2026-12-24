"""Independent deterministic oracle for a saved-observation monitoring workflow."""
import argparse,copy,hashlib,itertools,json,random,subprocess
from pathlib import Path
from tempfile import TemporaryDirectory
M=10**15
HERE=Path(__file__).resolve().parent

def oracle(data):
    groups={}
    for row in data["observations"]:
        groups.setdefault(row["entity"],[]).append((row["tick"],row["state"]))
    groups={k:sorted(groups[k]) for k in sorted(groups)}
    transitions=[];runs=[];pair_gaps=[];gaps=[];brackets=[];coverage=[]
    for entity, samples in groups.items():
        for (t,s),(u,w) in zip(samples,samples[1:]):
            if s!=w:
                transitions.append(dict(entity=entity,before_tick=t,after_tick=u,before_state=s,after_state=w,gap=u-t))
            if u-t>data["max_gap"]:
                gaps.append(dict(entity=entity,before_tick=t,after_tick=u,gap=u-t,excess=u-t-data["max_gap"]))
        batches=[list(g) for _,g in itertools.groupby(samples,key=lambda x:x[1])]
        for j,g in enumerate(batches):
            runs.append(dict(entity=entity,state=g[0][1],first_tick=g[0][0],last_tick=g[-1][0],sample_count=len(g),previous_different_tick=batches[j-1][-1][0] if j else None,next_different_tick=batches[j+1][0][0] if j+1<len(batches) else None))
        pairs={}
        for (t,s),(u,w) in zip(samples,samples[1:]):
            pairs.setdefault((s,w),[]).append(u-t)
        for (s,w),gs in sorted(pairs.items()):
            pair_gaps.append(dict(entity=entity,before_state=s,after_state=w,count=len(gs),gap_sum=sum(gs),min_gap=min(gs),max_gap=max(gs)))
    for q in data["cutoff_queries"]:
        a=groups.get(q["entity"],[]); t=q["tick"]
        before=max((x for x in a if x[0]<=t),default=(None,None))
        after=min((x for x in a if x[0]>=t),default=(None,None))
        brackets.append(dict(**q,before_tick=before[0],before_state=before[1],after_tick=after[0],after_state=after[1],exact_sample=before[0]==t))
    for w in data["windows"]:
        for entity, samples in groups.items():
            observed=[(t,s) for t,s in samples if w["start"]<=t<w["end"]]
            coverage.append(dict(window_id=w["id"],entity=entity,sample_count=len(observed),first_tick=observed[0][0] if observed else None,last_tick=observed[-1][0] if observed else None,observed_states=sorted({s for t,s in observed})))
    exact=[r for r in brackets if r["exact_sample"]]
    uncertain=[r for r in brackets if not r["exact_sample"]]
    empty_windows=[r for r in coverage if r["sample_count"]==0]
    observation_count=len(data["observations"])
    review=not observation_count or bool(transitions or uncertain or gaps or empty_windows)
    return dict(state_changes=transitions,observed_runs=runs,adjacent_gap_profiles=pair_gaps,sampling_gap_review=gaps,cutoff_evidence=brackets,exact_cutoff_observations=exact,uncertain_cutoff_review=uncertain,window_coverage=coverage,empty_window_review=empty_windows,observation_count=observation_count,change_count=len(transitions),sampling_gap_count=len(gaps),uncertain_cutoff_count=len(uncertain),empty_window_count=len(empty_windows),review_required=review,review_status="review_saved_evidence" if review else "no_flags_in_supplied_evidence",max_gap=data["max_gap"])

def fixtures():
    def rows(v):return [dict(entity=k,tick=t,state=s) for k,t,s in v]
    def queries(v):return [dict(id=f"q{i}",entity=k,tick=t) for i,(k,t) in enumerate(v)]
    def windows(v):return [dict(id=f"w{i}",start=s,end=e) for i,(s,e) in enumerate(v)]
    yield dict(observations=rows([("house-17",35,"listed"),("house-17",0,"listed"),("house-22",10,"listed"),("house-17",12,"price_changed"),("house-17",20,"listed"),("house-22",15,"listed"),("house-17",40,"removed_explicitly")]),max_gap=10,cutoff_queries=queries([("house-17",12),("house-17",30),("house-22",18),("house-999",10),("house-17",-1),("house-17",40)]),windows=windows([(0,16),(16,36),(36,41),(41,50)]))
    yield dict(observations=rows([("api",0,"up"),("api",10,"up"),("api",20,"up")]),max_gap=10,cutoff_queries=queries([("api",10)]),windows=windows([(0,11),(11,21)]))
    yield dict(observations=[],max_gap=0,cutoff_queries=queries([("unknown",0)]),windows=windows([(0,1)]))
    yield dict(observations=rows([("сервис",-M,"up"),("сервис",M,"up"),("other",0,"unknown")]),max_gap=2*M,cutoff_queries=queries([("сервис",0),("сервис",M),("other",0)]),windows=windows([(-M,M),(M-1,M)]))
    rng=random.Random(1928)
    for _ in range(20):
        vals=[(k,t,rng.choice(["reported_listed","reported_unknown","reported_removed"])) for k in ["a","б","🍊"][:rng.randrange(4)] for t in rng.sample(range(-20,21),rng.randrange(8))]
        rng.shuffle(vals)
        yield dict(observations=rows(vals),max_gap=rng.randrange(12),cutoff_queries=queries([(rng.choice(["a","б","🍊","unknown"]),rng.randrange(-22,23)) for j in range(rng.randrange(6))]),windows=windows([(-20,0),(0,20),(-5,5)]))

def refusals(data):
    r=data["observations"][0];q=data["cutoff_queries"][0];w=data["windows"][0]
    for k,v in (
        ("observations",[r,r]),("observations",[dict(r,tick=M+1)]),("observations",[dict(r,state="")]),("observations",[dict(r,unexpected=1)]),("observations",[dict(r,tick=True)]),
        ("observations",[dict(r,tick=j) for j in range(513)]),("observations",[dict(r,entity=str(j)) for j in range(65)]),
        ("max_gap",-1),("max_gap",2*M+1),("cutoff_queries",[q,q]),("cutoff_queries",[dict(q,tick=-M-1)]),("cutoff_queries",[dict(q,extra=True)]),
        ("windows",[w,w]),("windows",[dict(w,end=w["start"])]),("windows",[dict(w,end=M+1)]),("windows",[dict(w,id=str(j)) for j in range(33)]),
    ):
        yield dict(data,**{k:v})

def main():
    p=argparse.ArgumentParser();p.add_argument("cli",type=Path);p.add_argument("--expected-cli-sha256",required=True);a=p.parse_args()
    assert __debug__
    cli=a.cli.resolve(strict=True);assert hashlib.sha256(cli.read_bytes()).hexdigest()==a.expected_cli_sha256
    flow=HERE/"flow.loom";portable=HERE/"flow.loom.json"
    sample=json.loads((HERE/"input.json").read_bytes());expected=json.loads((HERE/"expected.json").read_bytes())
    ws=json.loads((HERE/"workspace.json").read_bytes())
    assert ws["formula"]==flow.read_text() and json.loads(ws["inputs"])==sample
    assert sample==next(fixtures()) and expected==oracle(sample)
    with TemporaryDirectory(prefix="sampled-monitoring-proof-") as tmp:
        t=Path(tmp);inp=t/"input.json"
        def run(*args,refused=False):
            x=subprocess.run([str(cli),*map(str,args)],cwd=t,stdin=subprocess.DEVNULL,capture_output=True,timeout=25)
            if refused:assert x.returncode==1 and not x.stdout,(args,x.returncode,x.stdout,x.stderr)
            else:assert x.returncode==0 and not x.stderr,(args,x.returncode,x.stderr)
            return x.stdout
        compiled=run("compile-text",flow)
        assert json.loads(compiled)==json.loads(portable.read_bytes()),"portable formula mismatch"
        good=list(fixtures())
        for d in good:
            inp.write_text(json.dumps(d,ensure_ascii=False))
            x=run("run-text",flow,"--input",inp);y=run("run",portable,"--input",inp)
            assert x==y and json.loads(x)==oracle(d),(d,x,y,oracle(d))
        bad=list(refusals(sample))
        for d in bad:
            inp.write_text(json.dumps(d,ensure_ascii=False))
            run("run-text",flow,"--input",inp,refused=True);run("run",portable,"--input",inp,refused=True)
        print(f"PASS sampled-state monitoring research: {len(good)} exact and {len(bad)} whole refusals in both DSL; authored/portable parity")
if __name__=="__main__":
    main()
