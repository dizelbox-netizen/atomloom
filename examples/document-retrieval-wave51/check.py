"""Independent exact retrieval and finite-rank oracles on fully synthetic documents."""
from collections import Counter, defaultdict
from fractions import Fraction as F
from itertools import combinations, product
from pathlib import Path
from math import prod
import copy
import json
import random
import subprocess
import sys
import tempfile

ops=[
    "records.build_positional_token_index","records.query_exact_phrase_positions",
    "records.query_ordered_token_minimum_windows","records.query_unordered_token_minimum_windows",
    "records.rank_bm25_explicit_idf_int","records.fuse_partial_reciprocal_ranks_int",
    "metrics.rank_biased_precision_int","metrics.expected_reciprocal_rank_int",
    "metrics.average_precision_unjudged_bounds_int","records.compare_document_shingle_jaccard_int",
    "records.find_document_shared_contiguous_passage_int",
]
ids=["index","phrases","ordered","unordered","bm25","fusion","rbp","err","ap_bounds","shingles","passages"]
ports=[
    {"documents":"records"},
    *[{"index":"object","query":"array"} for _ in range(3)],
    {"index":"object","weights":"records","k1_num":"int64","k1_den":"int64","b_num":"int64","b_den":"int64"},
    {"rankings":"records","rank_constant":"int64"},
    {"relevance":"array","p_num":"int64","p_den":"int64"},
    {"grades":"array","max_grade":"int64"},
    {"labels":"array"},
    {"documents":"records","shingle_size":"int64"},
    {"documents":"records"},
]
def rat(x):
    x=F(x);return dict(numerator=str(x.numerator),denominator=str(x.denominator))
def doc(id,*tokens):return dict(id=id,tokens=list(tokens))
def row(id,*docs):return dict(id=id,documents=list(docs))
def weight(t,n,d):return dict(token=t,numerator=n,denominator=d)
def index(documents):
    ds=sorted(documents,key=lambda d:d["id"])
    terms=sorted({t for d in ds for t in d["tokens"]})
    postings=[]
    for token in terms:
        postings.append(dict(token=token,postings=[
            dict(id=d["id"],positions=[i for i,t in enumerate(d["tokens"]) if t==token])
            for d in ds if token in d["tokens"]]))
    return dict(documents=[dict(id=d["id"],length=len(d["tokens"])) for d in ds],postings=postings)
def decode(index):
    # Independent sparse transpose from complete saved index.
    positions={(p["id"],i):t["token"] for t in index["postings"] for p in t["postings"] for i in p["positions"]}
    return [dict(id=d["id"],tokens=[positions[d["id"],i] for i in range(d["length"])])
            for d in sorted(index["documents"],key=lambda d:d["id"])]
def phrase(index,query):
    out=[]
    for d in decode(index):
        starts=[i for i in range(len(d["tokens"])-len(query)+1) if d["tokens"][i:i+len(query)]==query]
        if starts:out.append(dict(id=d["id"],starts=starts))
    return out
def windows(index,query,order):
    out=[]
    need=Counter(query)
    for d in decode(index):
        ts=d["tokens"];valid=[]
        for l in range(len(ts)):
            for r in range(l+1,len(ts)+1):
                sub=ts[l:r]
                ok=(any([sub[j] for j in chosen]==query for chosen in combinations(range(len(sub)),len(query)))
                    if order else all(Counter(sub)[t]>=n for t,n in need.items()))
                if ok:valid.append((l,r))
        if valid:
            best=min(r-l for l,r in valid)
            out.append(dict(id=d["id"],span=best,windows=[dict(start=l,end=r) for l,r in valid if r-l==best]))
    return out
def ordered(index,query):return windows(index,query,True)
def unordered(index,query):return windows(index,query,False)
def bm25(index,weights,k1_num,k1_den,b_num,b_den):
    docs=decode(index);k=F(k1_num,k1_den);b=F(b_num,b_den)
    avg=F(sum(len(d["tokens"]) for d in docs),len(docs))
    ranked=[]
    for d in docs:
        length=len(d["tokens"]);cs=[];score=F(0)
        for row in sorted(weights,key=lambda w:w["token"]):
            t=row["token"];f=d["tokens"].count(t)
            if not f:continue
            # Multiply numerator and normalization denominator through by avg.
            c=F(row["numerator"],row["denominator"])*f*(k+1)*avg/(f*avg+k*((1-b)*avg+b*length))
            cs.append(dict(token=t,frequency=f,contribution=rat(c)));score+=c
        ranked.append((score,dict(id=d["id"],length=length,score=rat(score),contributions=cs)))
    return [d for score,d in sorted(ranked,key=lambda r:(-r[0],r[1]["id"]))]
def rrf(rankings,rank_constant):
    all_ids=sorted({d for r in rankings for d in r["documents"]})
    result=[]
    for id in all_ids:
        observed=[dict(source=r["id"],rank=r["documents"].index(id)+1)
                  for r in sorted(rankings,key=lambda x:x["id"]) if id in r["documents"]]
        score=sum((F(1,rank_constant+p["rank"]) for p in observed),F(0))
        result.append((score,dict(id=id,score=rat(score),source_count=len(observed),positions=observed)))
    return [d for score,d in sorted(result,key=lambda r:(-r[0],r[1]["id"]))]
def rbp(relevance,p_num,p_den):
    p=F(p_num,p_den)
    return dict(observed=rat(sum(((1-p)*p**i for i,b in enumerate(relevance) if b),F(0))),
                unobserved_tail_mass=rat(p**len(relevance)))
def err(grades,max_grade):
    r=[F(2**g-1,2**max_grade) for g in grades]
    return dict(err=rat(sum((prod(1-q for q in r[:i])*q/F(i+1) for i,q in enumerate(r)),F(0))),
                continuation_probability=rat(prod(1-q for q in r)))
def ap_bounds(labels):
    unknown=[i for i,x in enumerate(labels) if x=="unjudged"]
    always={i for i,x in enumerate(labels) if x=="relevant"}
    bounds=[]
    for states in product((False,True),repeat=len(unknown)):
        ps=tuple(i for i,on in zip(unknown,states) if on)
        positives=sorted(always|set(ps))
        if positives:
            # Direct exact AP at relevant rank positions.
            score=sum((F(k+1,i+1) for k,i in enumerate(positives)),F(0))/len(positives)
            bounds.append((score,ps))
    if not bounds:return dict(minimum=None,maximum=None,possible_no_relevant=not always)
    lo=min(bounds,key=lambda x:(x[0],len(x[1]),tuple(-p for p in x[1])))
    hi=min(bounds,key=lambda x:(-x[0],len(x[1]),x[1]))
    return dict(minimum=dict(score=rat(lo[0]),unjudged_positive_positions=list(lo[1])),
                maximum=dict(score=rat(hi[0]),unjudged_positive_positions=list(hi[1])),
                possible_no_relevant=not always)
def shingles(documents,shingle_size):
    k=shingle_size
    sets=lambda ts:{tuple(ts[i:i+k]) for i in range(len(ts)-k+1)}
    result=[]
    for a,b in combinations(sorted(documents,key=lambda d:d["id"]),2):
        s,t=sets(a["tokens"]),sets(b["tokens"]);x,y=len(s&t),len(s|t)
        result.append(dict(left=a["id"],right=b["id"],intersection=x,union=y,jaccard=rat(F(x,y)) if y else None))
    return result
def passage(documents):
    result=[]
    for a,b in combinations(sorted(documents,key=lambda d:d["id"]),2):
        ts,us=a["tokens"],b["tokens"]
        hits=[(n,i,j) for n in range(1,min(len(ts),len(us))+1)
              for i in range(len(ts)-n+1) for j in range(len(us)-n+1)
              if ts[i:i+n]==us[j:j+n]]
        length,i,j=min(hits,key=lambda x:(-x[0],x[1],x[2])) if hits else (0,None,None)
        result.append(dict(left=a["id"],right=b["id"],length=length,left_start=i,right_start=j))
    return result
oracles=[index,phrase,ordered,unordered,bm25,rrf,rbp,err,ap_bounds,shingles,passage]
docs=[doc("empty"),doc("B","oak","red","oak"),doc("A","red","oak","red","pine")]
idx=index(docs)
sample=[dict(documents=docs),dict(index=idx,query=["red","oak"]),dict(index=idx,query=["oak","pine"]),
        dict(index=idx,query=["red","red","oak"]),dict(index=idx,weights=[weight("red",2,1),weight("oak",1,1)],k1_num=1,k1_den=1,b_num=0,b_den=1),
        dict(rankings=[row("s2","B","C"),row("s1","A","B")],rank_constant=1),
        dict(relevance=[True,False,True],p_num=1,p_den=2),dict(grades=[2,1,0],max_grade=2),
        dict(labels=["unjudged","nonrelevant","relevant","unjudged"]),
        dict(documents=docs,shingle_size=2),dict(documents=docs)]
def strict_equal(a,b):
    # Unlike Python's ordinary equality, distinguish booleans and integers.
    assert type(a) is type(b),(a,b,type(a),type(b))
    if isinstance(a,dict):
        assert set(a)==set(b)
        for k in a:strict_equal(a[k],b[k])
    elif isinstance(a,list):
        assert len(a)==len(b)
        for x,y in zip(a,b):strict_equal(x,y)
    else:assert a==b,(a,b)

def bundle():
    inputs={};data={};steps=[];outputs={};lines=["loom 1;","formula document_retrieval51;"]
    # The same explicitly supplied saved corpus feeds the index, shingle and
    # passage atoms. The index step's actual result flows to all four queries.
    for ident,ps,inp in zip(ids,ports,sample):
        for k,v in ps.items():
            if k=="index":continue
            key="documents" if k=="documents" else ident+"_"+k
            if key not in inputs:
                inputs[key]=v;data[key]=inp[k];lines.append(f"input {key}: {v};")
    for ident,op,ps in zip(ids,ops,ports):
        op+="@1.0.0"
        args={k:{"ref":"steps.index" if k=="index" else "inputs."+("documents" if k=="documents" else ident+"_"+k)} for k in ps}
        steps.append({"id":ident,"use":op,"with":args});outputs[ident]={"ref":"steps."+ident}
        lines.append(f"let {ident} = {op}("+", ".join(f"{k} = ${a['ref']}" for k,a in args.items())+");")
    lines.extend(f"output {ident} = $steps.{ident};" for ident in ids)
    return {"schema":1,"name":"document_retrieval51","inputs":inputs,"steps":steps,"outputs":outputs},"\n".join(lines)+"\n",data,{ident:f(**s) for ident,f,s in zip(ids,oracles,sample)}

def main():
    cli=Path(sys.argv[1]).resolve(strict=True);rng=random.Random(19935111)
    count=refused=0
    with tempfile.TemporaryDirectory() as td:
        p=Path(td);j=p/"f.json";t=p/"f.loom";q=p/"input.json"
        def run(i,inp,reject=False):
            nonlocal count,refused
            op=ops[i]+"@1.0.0";ps=ports[i]
            step={"id":"r","use":op,"with":{k:{"ref":"inputs."+k} for k in ps}}
            j.write_text(json.dumps(dict(schema=1,name="probe",inputs=ps,steps=[step],outputs={"report":{"ref":"steps.r"}})))
            t.write_text("loom 1;\nformula probe;\n"+"".join(f"input {k}: {v};\n" for k,v in ps.items())+
                         f"let r = {op}("+",".join(f"{k}=$inputs.{k}" for k in ps)+");\noutput report=$steps.r;\n")
            q.write_text(json.dumps(inp,ensure_ascii=False))
            rs=[subprocess.run([cli,cmd,f,"--input",q],capture_output=True,timeout=30,stdin=subprocess.DEVNULL) for cmd,f in (("run",j),("run-text",t))]
            if reject:
                assert all(r.returncode==1 and not r.stdout.strip() for r in rs),(i,inp,[(r.returncode,r.stderr,r.stdout) for r in rs])
                refused+=1;return
            assert all(not r.returncode and not r.stderr for r in rs),(i,inp,[r.stderr for r in rs])
            assert rs[0].stdout==rs[1].stdout
            got=json.loads(rs[0].stdout)["report"];strict_equal(got,oracles[i](**inp));count+=1
            return got
        for i,s in enumerate(sample):run(i,s)
        # Independent generated corpora include multiset repetition, Unicode
        # tokens, punctuation/delimiter collisions, empty docs and ties.
        alphabet=["a","b","c","é","🪴","1:a","a:2"]
        for trial in range(9):
            ds=[doc(f"d{k}",*[rng.choice(alphabet) for _ in range(rng.randrange(0,7))]) for k in range(rng.randrange(0,5))]
            ix=run(0,dict(documents=ds))
            if trial in (0,4,8):assert run(0,dict(documents=ds[::-1]))==ix
            for i in (1,2,3):
                qry=[rng.choice(alphabet) for _ in range(rng.randrange(1,4))]
                got=run(i,dict(index=ix,query=qry))
                if trial in (0,4,8):
                    perm=copy.deepcopy(ix);perm["documents"].reverse();perm["postings"].reverse()
                    for r in perm["postings"]:
                        r["postings"].reverse()
                        for ps in r["postings"]:ps["positions"].reverse()
                    assert run(i,dict(index=perm,query=qry))==got
            if any(d["tokens"] for d in ds):
                w=[weight(t,rng.randrange(0,8),rng.randrange(1,8)) for t in rng.sample(alphabet,3)]
                run(4,dict(index=ix,weights=w,k1_num=rng.randrange(1,5),k1_den=rng.randrange(1,4),b_num=1,b_den=rng.randrange(1,5)))
            rs=[row(f"s{k}",*rng.sample(["x","y","z","w"],rng.randrange(0,5))) for k in range(rng.randrange(0,5))]
            got=run(5,dict(rankings=rs,rank_constant=rng.randrange(0,12)))
            if trial in (0,4,8):
                # Keep rank order, permute only list sources.
                k=3;assert run(5,dict(rankings=rs,rank_constant=k))==run(5,dict(rankings=rs[::-1],rank_constant=k))
            run(6,dict(relevance=[rng.choice([True,False]) for _ in range(rng.randrange(0,9))],p_num=trial%3,p_den=3))
            m=rng.randrange(1,5);run(7,dict(grades=[rng.randrange(m+1) for _ in range(rng.randrange(0,9))],max_grade=m))
            run(8,dict(labels=[rng.choice(["relevant","nonrelevant","unjudged"]) for _ in range(rng.randrange(0,9))]))
            run(9,dict(documents=ds,shingle_size=rng.randrange(1,4)))
            run(10,dict(documents=ds))
        # Sharp-bound stress with exhaustive every assignment on 3^5 label
        # patterns in the fast independent oracle; sample selected cases via native CLI.
        for labs in product(("relevant","nonrelevant","unjudged"),repeat=5):
            ap_bounds(list(labs))
        for labs in [[],["unjudged"]*8,["nonrelevant"]*4,["unjudged","relevant","nonrelevant","unjudged","relevant"]]:
            run(8,dict(labels=labs))
        for i in (6,7):
            run(i,dict(relevance=[True]*128,p_num=999999,p_den=1000000) if i==6 else dict(grades=[16]*128,max_grade=16))
        run(9,dict(documents=[doc("a"),doc("b")],shingle_size=1))
        # Escaped literal tokens exercise the encoded byte ceiling, not
        # character-count approximations. Under cap is genuinely accepted.
        escaped="\x01"*128
        run(0,dict(documents=[doc("a",*([escaped]*512)),doc("b",*([escaped]*512))]))
        invalid=copy.deepcopy(idx);invalid["postings"].pop()
        duplicate=copy.deepcopy(idx);duplicate["postings"][0]["postings"][0]["positions"].append(0)
        wrong=copy.deepcopy(idx);wrong["postings"][0]["postings"][0]["id"]="unknown"
        out_of_range=copy.deepcopy(idx);out_of_range["postings"][0]["postings"][0]["positions"].append(4)
        duplicate_term=copy.deepcopy(idx);duplicate_term["postings"].append(copy.deepcopy(duplicate_term["postings"][0]))
        duplicate_posting=copy.deepcopy(idx);duplicate_posting["postings"][0]["postings"].append(copy.deepcopy(duplicate_posting["postings"][0]["postings"][0]))
        bad=[
            (0,dict(documents=[doc("x"),doc("x")])),(0,dict(documents=[doc("x","")])),(0,dict(documents=[doc("x","\uFFFD")])),
            (0,dict(documents=[doc("x","a"*129)])),(0,dict(documents=[doc(str(i)) for i in range(129)])),
            (0,dict(documents=[doc("x",*(["a"]*513))])),(0,dict(documents=[doc(str(i),*(["a"]*512)) for i in range(9)])),
            (1,dict(index=idx,query=[])),(1,dict(index=idx,query=["a"]*65)),(1,dict(index=invalid,query=["red"])),
            (2,dict(index=duplicate,query=["red"])),(2,dict(index=out_of_range,query=["oak"])),(3,dict(index=wrong,query=["red"])),
            (3,dict(index=idx,query=[1])),(4,dict(sample[4],b_num=2)),
            (4,dict(sample[4],k1_num=0)),(4,dict(sample[4],weights=[weight("red",1,0)])),
            (4,dict(sample[4],weights=[weight("red",1,1),weight("red",2,1)])),
            (4,dict(sample[4],index=index([doc("empty")]))),
            (5,dict(rankings=[row("s","x","x")],rank_constant=1)),(5,dict(rankings=[row("s","x"),row("s","y")],rank_constant=1)),
            (5,dict(rankings=[],rank_constant=-1)),(5,dict(rankings=[row("s",*map(str,range(129)))],rank_constant=1)),
            (6,dict(relevance=[1],p_num=1,p_den=2)),(6,dict(relevance=[True],p_num=1,p_den=1)),
            (6,dict(relevance=[True],p_num=1,p_den=0)),(7,dict(grades=[3],max_grade=2)),(7,dict(grades=[True],max_grade=2)),
            (7,dict(grades=[],max_grade=17)),(8,dict(labels=["unknown"])),(8,dict(labels=["relevant"]*129)),
            (9,dict(documents=docs,shingle_size=0)),(9,dict(documents=[doc(str(i)) for i in range(65)],shingle_size=1)),
            (10,dict(documents=[doc(str(i),*(["a"]*512)) for i in range(5)])),
            (1,dict(index=dict(idx,unexpected=True),query=["red"])),
            (1,dict(index=duplicate_term,query=["red"])),
            (3,dict(index=duplicate_posting,query=["red"])),
            (5,dict(rankings=[row(f"s{j}",*(f"{j}/{k}" for k in range(128))) for j in range(5)],rank_constant=1)),
            (0,dict(documents=[doc(str(i),*([escaped]*512)) for i in range(3)])),
        ]
        for i,inp in bad:run(i,inp,True)
        here=Path(__file__).parent;portable,text,data,expected=bundle()
        assert json.loads((here/"formula.json").read_text())==portable and (here/"formula.loom").read_text()==text
        assert json.loads((here/"input.json").read_text())==data;strict_equal(json.loads((here/"expected.json").read_text()),expected)
        rs=[subprocess.run([cli,cmd,here/f,"--input",here/"input.json"],capture_output=True,timeout=30,stdin=subprocess.DEVNULL) for cmd,f in (("run","formula.json"),("run-text","formula.loom"))]
        assert all(r.returncode==0 and not r.stderr for r in rs) and rs[0].stdout==rs[1].stdout;strict_equal(json.loads(rs[0].stdout),expected)
    print(f"{count} positive oracle cases, {refused} whole refusals, both DSL; 11-atom composed retrieval bundle")
if __name__=="__main__":main()
