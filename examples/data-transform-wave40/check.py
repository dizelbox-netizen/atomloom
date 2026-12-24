"""Independent synthetic discrete multi-resource capacity and fair allocation oracle."""
import argparse
import hashlib
import itertools
import json
from pathlib import Path
import random
import subprocess
import tempfile
MIN,MAX=-(1<<63),(1<<63)-1
def key(r):return r['resource'],r['tick']
def slots(d):return {key(r):r['capacity'] for r in d['slots']}
def slack(d):
    s=slots(d);out=[]
    for k in dict.fromkeys(list(s)+[key(r) for r in d['uses']]):
        n=sum(r['amount'] for r in d['uses'] if key(r)==k);c=s.get(k)
        out.append(dict(resource=k[0],tick=k[1],capacity=c,used=str(n),slack=str(c-n) if c is not None else None,status='unknown' if c is None else 'within' if c>=n else 'over'))
    return out
def windows(d):
    s=slots(d);ts=sorted({t for k,t in s if all(s.get((q['resource'],t),0)>=q['amount'] for q in d['needs'])});out=[]
    for _,g in itertools.groupby(enumerate(ts),key=lambda p:p[1]-p[0]):
        a=[t for i,t in g];out.append(dict(start=a[0],end=a[-1],count=len(a)))
    return out
def rigid(d):
    s=slots(d);ts=sorted({t for k,t in s});out=[]
    for r in d['requests']:
        valid=[]
        for start in ts:
            end=start+r['duration']-1
            if r['earliest']<=start and end<=r['latest'] and all(s.get((q['resource'],t),0)>=q['amount'] for t in range(start,end+1) for q in r['needs']):valid.append(start)
        if not valid:out.append(dict(id=r['id'],status='unplaced',start=None,end=None));continue
        start=min(valid);end=start+r['duration']-1
        for t in range(start,end+1):
            for q in r['needs']:s[q['resource'],t]-=q['amount']
        out.append(dict(id=r['id'],status='placed',start=start,end=end))
    return out
def divisible(d):
    s=slots(d);ts=sorted({t for k,t in s});out=[]
    for r in d['requests']:
        available=[(t,min(r['max_per_tick'],s.get((r['resource'],t),0))) for t in ts if r['earliest']<=t<=r['latest']]
        if sum(v for t,v in available)<r['amount']:out.append(dict(id=r['id'],status='unplaced',parts=[]));continue
        rem=r['amount'];parts=[]
        for t,v in available:
            x=min(rem,v)
            if x:parts.append(dict(tick=t,amount=x));s[r['resource'],t]-=x;rem-=x
        out.append(dict(id=r['id'],status='placed',parts=parts))
    return out
def bundles(d):
    s=slots(d);out=[]
    for r in d['bundles']:
        bad=[i for i,u in enumerate(r['uses']) if s.get(key(u),0)<u['amount']]
        if not bad:
            for u in r['uses']:s[key(u)]-=u['amount']
        out.append(dict(id=r['id'],accepted=not bad,insufficient_uses=bad))
    return out
def fair(d):
    # Direct unit-at-a-time allocation to lowest currently filled eligible demand, input ordinal tie.
    req=d['requests'];a=[0]*len(req)
    for _ in range(d['capacity']):
        eligible=[i for i,r in enumerate(req) if a[i]<r['demand']]
        if not eligible:break
        i=min(eligible,key=lambda i:(a[i],i));a[i]+=1
    return [dict(id=r['id'],allocated=a[i],unfilled=r['demand']-a[i]) for i,r in enumerate(req)]
OPS=[
 ('records.build_resource_tick_slack_int',{'slots':'records','uses':'records'},slack),
 ('records.find_joint_resource_tick_windows_int',{'slots':'records','needs':'records'},windows),
 ('records.plan_ordered_resource_tick_requests_int',{'slots':'records','requests':'records'},rigid),
 ('records.plan_divisible_resource_tick_work_int',{'slots':'records','requests':'records'},divisible),
 ('records.admit_resource_tick_bundles_int',{'slots':'records','bundles':'records'},bundles),
 ('records.allocate_max_min_integer_fair_int',{'capacity':'int64','requests':'records'},fair)]
def cases(i,r):
    ticks=[MIN,-2,-1,0,1,2,MAX];resources='ab';cells=list(itertools.product(resources,ticks))
    ss=[dict(resource=k,tick=t,capacity=r.choice([0,1,2,4,MAX])) for k,t in r.sample(cells,r.randrange(len(cells)+1))]
    def needs():return [dict(resource=k,amount=r.choice([1,2,MAX])) for k in r.sample(list(resources),r.randrange(1,3))]
    def uses(n):return [dict(resource=k,tick=t,amount=r.choice([1,2,MAX])) for k,t in r.sample(cells,n)]
    if i==0:return dict(slots=ss,uses=uses(4)+uses(4))
    if i==1:return dict(slots=ss,needs=needs())
    if i in (2,3):
        rows=[]
        for j in range(r.randrange(7)):
            a,b=sorted(r.choices(ticks,k=2));x=dict(id=str(j),earliest=a,latest=b)
            if i==2:x.update(duration=r.randrange(1,4),needs=needs())
            else:x.update(resource=r.choice(resources),amount=r.choice([1,3,MAX]),max_per_tick=r.choice([1,2,MAX]))
            rows.append(x)
        return dict(slots=ss,requests=rows)
    if i==4:return dict(slots=ss,bundles=[dict(id=str(j),uses=uses(r.randrange(1,4))) for j in range(r.randrange(6))])
    return dict(capacity=r.randrange(40),requests=[dict(id=str(j),demand=r.choice([0,1,2,4,MAX])) for j in range(r.randrange(10))])
BAD=[dict(slots=[dict(resource='a',tick=0,capacity=-1)],uses=[]),dict(slots=[],needs=[]),dict(slots=[],requests=[dict(id='a',earliest=0,latest=0,duration=0,needs=[dict(resource='r',amount=1)])]),dict(slots=[],requests=[dict(id='a',resource='r',earliest=0,latest=0,amount=0,max_per_tick=1)]),dict(slots=[],bundles=[dict(id='x',uses=[])]),dict(capacity=-1,requests=[])]
def main():
    p=argparse.ArgumentParser(description=__doc__);p.add_argument("cli",type=Path);p.add_argument("--expected-cli-sha256",required=True)
    a=p.parse_args();cli=a.cli.resolve(strict=True);assert hashlib.sha256(cli.read_bytes()).hexdigest()==a.expected_cli_sha256
    def call(*v):return subprocess.run([str(cli),*map(str,v)],capture_output=True,timeout=20)
    rng=random.Random(1688)
    with tempfile.TemporaryDirectory(prefix="wave40-proof-") as tmp:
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
