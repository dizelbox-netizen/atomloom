
# Independent direct synthetic review oracle. Optional native dual-form gate.
import argparse, copy, json, pathlib, re, subprocess, tempfile
HERE=pathlib.Path(__file__).parent
def strict(a,b):
    assert type(a) is type(b),(a,b)
    if isinstance(a,dict):
        assert a.keys()==b.keys(),(a.keys(),b.keys())
        for k in a: strict(a[k],b[k])
    elif isinstance(a,list):
        assert len(a)==len(b),(len(a),len(b))
        for x,y in zip(a,b):strict(x,y)
    else:assert a==b,(a,b)
def oracle(data):
    claims=data["claims"];discovery=data["discovery"];evidence=data["evidence"]
    for arr,k in ((claims,"claim_id"),(discovery,"signal_id"),(evidence,"record_id")):
        assert all(type(r.get(k)) is str for r in arr), "fixture oracle requires string identity keys"
        assert len({r[k] for r in arr})==len(arr)
    assert all(type(r.get("claim_id")) is str for r in discovery+evidence), "fixture oracle requires string claim references"
    ids={r["claim_id"] for r in claims}
    def valid(r,k,pattern):
        v=r.get(k);return isinstance(v,str) and bool(re.fullmatch(pattern,v))
    work=lambda r:valid(r,"work_id",r"work-[A-Z][0-9]+")
    url=lambda r:valid(r,"url",r"https://example[.]invalid/[A-Za-z0-9/_-]+")
    located=lambda r:valid(r,"locator",r"section-[1-9][0-9]*")
    family=lambda r:valid(r,"evidence_family",r"family-[A-Z][0-9]+")
    kd=[r for r in discovery if r["claim_id"] in ids]
    dv=[r for r in kd if work(r) and url(r)]
    known=[r for r in evidence if r["claim_id"] in ids]
    reviewed=lambda r:r.get("role")=="source_evidence" and r.get("access_grade")=="reviewed_excerpt" and work(r) and url(r) and located(r)
    support=[r for r in known if reviewed(r) and r.get("relation")=="supports" and r.get("independence_label")=="declared_independent" and family(r)]
    contra=[r for r in known if reviewed(r) and r.get("relation")=="contradicts"]
    unknown=[r for r in known if r not in support and r not in contra]
    def count(rows,key,field):
        groups={}
        for r in rows:groups.setdefault(r[key],[]).append(r[field])
        return [dict(group=k,rows=len(v),distinct=len(set(v))) for k,v in groups.items()]
    cw=count(support,"claim_id","work_id");cf=count(support,"claim_id","evidence_family")
    wf=[r for r in count(support,"work_id","evidence_family") if r["distinct"]>1]
    uw=[r for r in count(support,"url","work_id") if r["distinct"]>1]
    badw={r["group"] for r in wf};badu={r["group"] for r in uw}
    fw=[r for r in support if r["work_id"] in badw];fu=[r for r in support if r["url"] in badu]
    blocked={r["claim_id"] for r in unknown+contra+fw+fu}
    ready=[]
    for c in claims:
        k=c["claim_id"];e=[r for r in support if r["claim_id"]==k]
        if len({r["work_id"] for r in e})>=2 and len({r["evidence_family"] for r in e})>=2 and k not in blocked:ready.append(c)
    return dict(known_discovery=kd,orphan_discovery=[r for r in discovery if r["claim_id"] not in ids],discovery_unknowns=[r for r in kd if r not in dv],discovery_work_counts=count(dv,"claim_id","work_id"),discovery_url_counts=count(dv,"claim_id","url"),known_evidence=known,orphan_evidence=[r for r in evidence if r["claim_id"] not in ids],qualified_support=support,reviewed_contradictions=contra,unknown_or_unqualified_evidence=unknown,support_distinct_work_counts=cw,support_distinct_url_counts=count(support,"claim_id","url"),support_labeled_family_counts=cf,conflicting_work_family_labels=wf,conflicting_url_work_labels=uw,support_with_conflicting_family=fw,support_with_conflicting_url=fu,ready_for_human_review=ready,needs_evidence_review=[c for c in claims if c not in ready])
def scenarios(data):
    yield "base",data
    a=copy.deepcopy(data)
    for r in a["discovery"]:r["rank"]=10000-r["rank"]
    yield "rank perturbation",a
    a=copy.deepcopy(data);a["discovery"]=[];yield "no discovery",a
    a=copy.deepcopy(data);a["evidence"]=[];yield "no evidence",a
    a=copy.deepcopy(data);a["evidence"]=[r for r in a["evidence"] if r["work_id"]!="work-B1"];yield "same work multiple URLs",a
    a=copy.deepcopy(data);a["evidence"]=[r for r in a["evidence"] if r["access_grade"]!="unknown"];yield "counterfactual no unknown evidence",a
    a=copy.deepcopy(data);a["evidence"]=[r for r in a["evidence"] if r["relation"]!="contradicts"];yield "counterfactual no contradiction",a
    a=copy.deepcopy(data);a["evidence"][1]["evidence_family"]="family-Q1";yield "same work conflicting label",a
def ids(result):return [r["claim_id"] for r in result["ready_for_human_review"]]
def main():
    p=argparse.ArgumentParser();p.add_argument("--oracle-only",action="store_true");p.add_argument("--binary",type=pathlib.Path);a=p.parse_args()
    assert a.oracle_only != bool(a.binary)
    data=json.loads((HERE/"input.json").read_text());expected=json.loads((HERE/"expected.json").read_text());strict(oracle(data),expected)
    want=[["claim-1"],["claim-1"],["claim-1"],[],[],["claim-1","claim-4"],["claim-1","claim-5"],[]]
    cases=list(scenarios(data));assert len(cases)==len(want)
    for (_,d),v in zip(cases,want):assert ids(oracle(d))==v
    if a.oracle_only:
        print("PASS 8 synthetic oracle scenarios and exact fixture; native not executed");return
    binary=a.binary.resolve(strict=True)
    with tempfile.TemporaryDirectory() as tmp:
        path=pathlib.Path(tmp)/"input.json"
        for name,d in cases:
            path.write_text(json.dumps(d))
            runs=[subprocess.run([str(binary),cmd,str(HERE/file),"--input",str(path)],capture_output=True,timeout=30,stdin=subprocess.DEVNULL) for cmd,file in [("run","formula.json"),("run-text","formula.loom")]]
            assert all(x.returncode==0 and not x.stderr for x in runs),name
            assert runs[0].stdout==runs[1].stdout,name
            strict(json.loads(runs[0].stdout),oracle(d))
        for field,key in [("claims","claim_id"),("evidence","record_id"),("discovery","signal_id")]:
            for reason in ("duplicate","missing","null","boolean","mixed"):
                d=copy.deepcopy(data)
                if reason=="duplicate":d[field].append(copy.deepcopy(d[field][0]))
                elif reason=="missing":del d[field][0][key]
                elif reason=="null":d[field][0][key]=None
                elif reason=="boolean":d[field][0][key]=True
                else:
                    assert len(d[field])>1 and type(d[field][1][key]) is str
                    d[field][0][key]=42
                path.write_text(json.dumps(d))
                runs=[subprocess.run([str(binary),cmd,str(HERE/file),"--input",str(path)],capture_output=True,timeout=30,stdin=subprocess.DEVNULL) for cmd,file in [("run","formula.json"),("run-text","formula.loom")]]
                assert all(x.returncode==1 and not x.stdout.strip() for x in runs),(field,key,reason)
    print("PASS 8 native dual-DSL synthetic scenarios, 15 whole refusals; no external actions")
if __name__=="__main__":main()
