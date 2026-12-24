"""Independent exact synthetic trace topology and timing evidence oracle."""
import argparse
from fractions import Fraction
import hashlib
import itertools
import json
from pathlib import Path
import random
import subprocess
import tempfile
MIN,MAX=-(1<<63),(1<<63)-1
def dur(r):return r['end']-r['start']
def active(rows,x):return [r for r in rows if r['start']<=x<r['end']]
def segments(rows):
    points=sorted({r[k] for r in rows for k in ('start','end')})
    return [(b-a,Fraction(a+b,2)) for a,b in zip(points,points[1:])]
def group(rows,fields):
    ks=list(dict.fromkeys(tuple(r[k] for k in fields) for r in rows))
    return [(key,[r for r in rows if tuple(r[k] for k in fields)==key]) for key in ks]
def occupancy(d):
    out=[]
    for (tr,s),xs in group(d['spans'],['trace_id','service']):
        levels=[(w,len(active(xs,x))) for w,x in segments(xs)]
        out.append(dict(trace_id=tr,service=s,span_count=len(xs),busy_ticks=str(sum(w for w,n in levels if n)),span_ticks=str(sum(map(dur,xs))),peak_concurrent=max(n for w,n in levels)))
    return out
def parents(rows):return {(r['trace_id'],r['span_id']):r for r in rows}
def stats(xs):return dict(count=len(xs),trace_count=len({r['trace_id'] for r in xs}),sum_ticks=str(sum(map(dur,xs))),min_ticks=str(min(map(dur,xs))),max_ticks=str(max(map(dur,xs))))
def edges(d):
    rows=d['spans'];idx=parents(rows);edges=[]
    for r in rows:
        if r['parent_id'] is None:continue
        p=idx[r['trace_id'],r['parent_id']]
        if p['service']!=r['service']:edges.append(dict(r,parent_service=p['service'],child_service=r['service']))
    return [dict(parent_service=a,child_service=b,**stats(xs)) for (a,b),xs in group(edges,['parent_service','child_service'])]
def siblings(d):
    out=[]
    for (i,a),(j,b) in itertools.combinations(enumerate(d['spans']),2):
        if a['trace_id']!=b['trace_id'] or a['parent_id'] is None or a['parent_id']!=b['parent_id']:continue
        lo,hi=max(a['start'],b['start']),min(a['end'],b['end'])
        if lo<hi:out.append(dict(trace_id=a['trace_id'],parent_id=a['parent_id'],left_ordinal=i,right_ordinal=j,start=lo,end=hi,overlap_ticks=str(hi-lo)))
    return out
def paths(d):
    rows=d['spans'];idx=parents(rows)
    parentkeys={(r['trace_id'],r['parent_id']) for r in rows}
    def path(r):
        if r['parent_id'] is None:return [r]
        return path(idx[r['trace_id'],r['parent_id']])+[r]
    out=[]
    for i,r in enumerate(rows):
        if (r['trace_id'],r['span_id']) in parentkeys:continue
        p=path(r);out.append(dict(trace_id=r['trace_id'],leaf_ordinal=i,span_ids=[s['span_id'] for s in p],services=[s['service'] for s in p],operations=[s['operation'] for s in p]))
    return out
def profiles(d):
    return [dict(service=s,operation=o,**stats(xs)) for (s,o),xs in group(d['spans'],['service','operation'])]
def overlaps(d):
    gs=group(d['spans'],['trace_id','service']);out=[]
    for ((tr,a),l),((tr2,b),r) in itertools.combinations(gs,2):
        if tr!=tr2:continue
        both=lo=ro=0
        for w,x in segments(l+r):
            la,ra=bool(active(l,x)),bool(active(r,x))
            if la and ra:both+=w
            elif la:lo+=w
            elif ra:ro+=w
        out.append(dict(trace_id=tr,left_service=a,right_service=b,both_ticks=str(both),left_only_ticks=str(lo),right_only_ticks=str(ro)))
    return out
OPS=[
 ('records.group_trace_service_occupancy_int',{'spans':'records'},occupancy),
 ('records.group_trace_service_edge_profiles_int',{'spans':'records'},edges),
 ('records.find_trace_sibling_overlaps_int',{'spans':'records'},siblings),
 ('records.materialize_trace_leaf_paths_int',{'spans':'records'},paths),
 ('records.group_trace_operation_profiles_int',{'spans':'records'},profiles),
 ('records.compare_trace_service_overlap_int',{'spans':'records'},overlaps)]
def cases(i,r):
    rows=[];ticks=[MIN,-3,-2,-1,0,1,2,3,MAX]
    for j in range(r.randrange(14)):
        tr=r.choice('xy');prev=[s for s in rows if s['trace_id']==tr]
        p=r.choice(prev+[None]) if prev else None
        allowed=ticks if p is None else [x for x in ticks if p['start']<=x<=p['end']]
        a,b=sorted(r.sample(allowed,2));rows.append(dict(trace_id=tr,span_id=str(j),parent_id=p['span_id'] if p else None,service=r.choice('abc'),operation=r.choice('pq'),start=a,end=b))
    r.shuffle(rows);return dict(spans=rows)
R=dict(trace_id='x',span_id='a',parent_id=None,service='s',operation='o',start=0,end=1)
BAD=[dict(spans=[dict(R,end=0)]),dict(spans=[dict(R,parent_id='missing')]),dict(spans=[R,R]),dict(spans=[dict(R,parent_id='a')]),dict(spans=[dict(R,operation='')]),dict(spans=[R,dict(R,span_id='b',parent_id='a',end=2)])]
def main():
    p=argparse.ArgumentParser(description=__doc__);p.add_argument("cli",type=Path);p.add_argument("--expected-cli-sha256",required=True)
    a=p.parse_args();cli=a.cli.resolve(strict=True);assert hashlib.sha256(cli.read_bytes()).hexdigest()==a.expected_cli_sha256
    def call(*v):return subprocess.run([str(cli),*map(str,v)],capture_output=True,timeout=20)
    rng=random.Random(1778)
    with tempfile.TemporaryDirectory(prefix="wave43-proof-") as tmp:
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
