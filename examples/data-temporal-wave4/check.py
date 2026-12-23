"""Independent deterministic oracle suite for six effective-dated record atoms."""
import argparse
import hashlib
import json
from pathlib import Path
import random
import subprocess
import tempfile
MIN,MAX=-(1<<63),(1<<63)-1
def validity(d):
    events=d["events"];out=[]
    for i,r in sorted(enumerate(events),key=lambda x:(x[1]["key"],x[1]["at"])):
        end=min([x["at"] for x in events if x["key"]==r["key"] and x["at"]>r["at"]]+[d["end"]])
        out.append(dict(key=r["key"],event_ordinal=i,start=r["at"],end=end))
    return out
def containment(d):
    out=[]
    for i,c in enumerate(d["children"]):
        g=[(j,p) for j,p in enumerate(d["parents"]) if p["key"]==c["key"]]
        match=[j for j,p in g if p["start"]<=c["start"] and c["end"]<=p["end"]]
        overlap=any(c["start"]<p["end"] and p["start"]<c["end"] for _,p in g)
        out.append(dict(child_ordinal=i,parent_ordinal=match[0] if match else None,state="contained" if match else "crossing" if overlap else "gap" if g else "unknown_key"))
    return out
def occurrences(d):
    a,b=d["left"],d["right"];out=[];used=set()
    for i,r in enumerate(a):
        k=r["key"];j=next((j for j,x in enumerate(b) if x["key"]==k and j not in used),None)
        if j is not None:used.add(j)
        out.append(dict(key=k,left_ordinal=i,right_ordinal=j))
    out.extend(dict(key=r["key"],left_ordinal=None,right_ordinal=j) for j,r in enumerate(b) if j not in used)
    return out
def revisions(d):
    a={x["key"]:x for x in d["before"]};b={x["key"]:x for x in d["after"]};out=[]
    for k in sorted(a.keys()|b.keys()):
        x,y=a.get(k),b.get(k);xv=x["version"] if x else None;yv=y["version"] if y else None
        changed=(type(x["payload"])!=type(y["payload"]) or x["payload"]!=y["payload"]) if x and y else None
        state="added" if not x else "removed" if not y else "forward" if yv>xv else "regression" if yv<xv else "same_version_conflict" if changed else "unchanged"
        out.append(dict(key=k,before_version=xv,after_version=yv,payload_changed=changed,state=state))
    return out
def cutoff(d):
    return [dict(ordinal=i,state="invalid_chronology" if x["available"]<x["observed"] else "future_observation" if x["observed"]>x["decision"] else "not_available" if x["available"]>x["decision"] else "eligible") for i,x in enumerate(d["rows"])]
def ancestry(d):
    path=[];v=d["head"]
    for _ in range(len(d["rows"])+1):
        hit=next(((i,r) for i,r in enumerate(d["rows"]) if r["key"]==d["key"] and r["version"]==v),None)
        if hit is None:return dict(path=path,state="missing_predecessor" if path else "missing_head",stop_version=v)
        i,r=hit;path.append(dict(ordinal=i,version=v));p=r["previous"]
        if p is None:return dict(path=path,state="root",stop_version=None)
        if p>=v:return dict(path=path,state="nonincreasing",stop_version=p)
        v=p
    raise AssertionError("unreachable")
OPS=[
 ("records.build_keyed_validity_int",{"events":"records","end":"int64"},validity),
 ("records.match_keyed_interval_containment_int",{"children":"records","parents":"records"},containment),
 ("records.align_occurrences_by_key",{"left":"records","right":"records"},occurrences),
 ("records.audit_snapshot_revisions_int",{"before":"records","after":"records"},revisions),
 ("records.audit_bitemporal_cutoff_int",{"rows":"records"},cutoff),
 ("records.trace_revision_ancestry_int",{"rows":"records","key":"string","head":"int64"},ancestry)]
def cases(i,r):
    if i==0:
        events=[dict(key=k,at=t) for k in "ab" for t in r.sample([MIN,-1,0,1,2],r.randrange(0,6))];r.shuffle(events);return dict(events=events,end=MAX)
    if i==1:
        parents=[dict(key=k,start=a,end=b) for k in "ab" for a,b in zip([-5,0,4],[0,2,6]) if r.randrange(3)];r.shuffle(parents)
        children=[dict(key=r.choice("abc"),**dict(zip(["start","end"],sorted(r.sample(range(-6,8),2))))) for _ in range(12)]
        return dict(children=children,parents=parents)
    if i==2:return {s:[dict(key=r.choice("abc")) for _ in range(r.randrange(0,15))] for s in ("left","right")}
    if i==3:return {s:[dict(key=k,version=r.choice([MIN,MAX,0,1]),payload=r.choice([None,False,0,"0"])) for k in "abc" if r.randrange(3)] for s in ("before","after")}
    if i==4:return dict(rows=[dict(observed=r.choice([MIN,MAX,0,1]),available=r.choice([MIN,MAX,0,1]),decision=r.choice([MIN,MAX,0,1])) for _ in range(15)])
    rows=[dict(key=k,version=v,previous=r.choice([None,-1,0,1,2,3])) for k in "ab" for v in range(4) if r.randrange(3)];r.shuffle(rows)
    return dict(rows=rows,key=r.choice("ab"),head=r.randrange(-1,5))
BAD=[
 dict(events=[dict(key="x",at=0),dict(key="x",at=0)],end=1),
 dict(children=[],parents=[dict(key="x",start=0,end=2),dict(key="x",start=1,end=3)]),
 dict(left=[dict(key=True)],right=[]),
 dict(before=[dict(key="x",version=0,payload=None),dict(key="x",version=1,payload=None)],after=[]),
 dict(rows=[dict(observed=0,available=1,decision=True)]),
 dict(rows=[dict(key="x",version=0,previous=None),dict(key="x",version=0,previous=None)],key="x",head=0)
]
def main():
    p=argparse.ArgumentParser(description=__doc__);p.add_argument("cli",type=Path);p.add_argument("--expected-cli-sha256",required=True)
    a=p.parse_args();cli=a.cli.resolve(strict=True);assert hashlib.sha256(cli.read_bytes()).hexdigest()==a.expected_cli_sha256
    def call(*v):return subprocess.run([str(cli),*map(str,v)],capture_output=True,timeout=20)
    rng=random.Random(605)
    with tempfile.TemporaryDirectory(prefix="wave4-proof-") as tmp:
        t=Path(tmp);src=t/"f.loom";canonical=t/"f.json";data=t/"input.json"
        for i,(name,ports,oracle) in enumerate(OPS):
            src.write_text("loom 1;\nformula proof;\n"+"".join(f"input {k}: {v};\n" for k,v in ports.items())+
                           f"let result = {name}@1.0.0("+",".join(f"{k}=$inputs.{k}" for k in ports)+");\noutput result=$steps.result;\n")
            compiled=call("compile-text",src);assert compiled.returncode==0,compiled.stderr;canonical.write_bytes(compiled.stdout)
            for j in range(26):
                d=BAD[i] if j==25 else cases(i,rng);data.write_text(json.dumps(d,separators=(",",":")))
                x=call("run-text",src,"--input",data);y=call("run",canonical,"--input",data)
                if j==25:assert x.returncode!=0 and y.returncode!=0 and not x.stdout and not y.stdout
                else:
                    assert x.returncode==y.returncode==0,(name,x.stderr,y.stderr)
                    assert x.stdout==y.stdout and json.loads(x.stdout)==dict(result=oracle(d)),name
            print(name,"PASS 25 exact/1 refusal both DSL")
if __name__=="__main__":main()
