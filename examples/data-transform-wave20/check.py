"""Independent synthetic oracle for six relation and rule transformations."""
import argparse
from fractions import Fraction
import hashlib
import json
from pathlib import Path
import random
import subprocess
import tempfile
MIN,MAX=-(1<<63),(1<<63)-1
def canonical(x):return json.dumps(x,sort_keys=True,separators=(',',':'))
def pack(d):
    key=d['field'];dictionary=[];codes=[];rows=[]
    for r in d['rows']:
        if key not in r:codes.append(None)
        else:
            v=r[key];seen=[canonical(x) for x in dictionary]
            if canonical(v) not in seen:dictionary.append(v);seen.append(canonical(v))
            codes.append(seen.index(canonical(v)))
        rows.append({k:v for k,v in r.items() if k!=key})
    return dict(field=key,dictionary=dictionary,codes=codes,rows=rows)
def unpack(d):
    x=d['data'];return [dict(r,**({x['field']:x['dictionary'][i]} if i is not None else {})) for r,i in zip(x['rows'],x['codes'])]
def grid(d):
    m={(r['at'],r['channel']):r['value'] for r in d['rows']}
    return [dict(at=t,channel=c,present=(t,c) in m,value=m.get((t,c))) for t in d['ticks'] for c in d['channels']]
def freshness(d):
    out=[]
    for k in d['keys']:
        for s in d['sources']:
            xs=[(i,r) for i,r in enumerate(d['rows']) if r['key']==k and r['source']==s and r['at']<=d['cutoff']]
            if not xs:out.append(dict(key=k,source=s,status='absent',at=None,age=None,value=None,ordinal=None));continue
            i,r=max(xs,key=lambda x:x[1]['at']);age=d['cutoff']-r['at']
            out.append(dict(key=k,source=s,status='fresh' if age<=d['max_age'] else 'stale',at=r['at'],age=str(age),value=r['value'],ordinal=i))
    return out
def ages(d):
    out=[];rows=d['rows']
    for i,r in enumerate(rows):
        history=[x for x in rows[:i] if x['key']==r['key']]
        previous=history[-1] if history else None
        change=r['at']
        for x in reversed(history):
            if canonical(x['value'])!=canonical(r['value']):break
            change=x['at']
        out.append(dict(ordinal=i,previous_age=str(r['at']-previous['at']) if previous else None,value_age=str(r['at']-change),changed=bool(previous and canonical(previous['value'])!=canonical(r['value']))))
    return out
def exposures(d):
    rows=d['rows'];out=[]
    for i,r in enumerate(rows):
        next_at=next((x['at'] for x in rows[i+1:] if x['key']==r['key']),d['end'])
        out.append(dict(ordinal=i,key=r['key'],start=r['at'],end=min(next_at,r['at']+d['max_age']),value=r['value']))
    return out
OPS=[
 ('records.pack_dictionary_field',{'rows':'records','field':'string'},pack),
 ('records.unpack_dictionary_field',{'data':'object'},unpack),
 ('records.align_channel_tick_grid_int',{'rows':'records','channels':'array','ticks':'array'},grid),
 ('records.group_source_freshness_int',{'rows':'records','keys':'array','sources':'array','cutoff':'int64','max_age':'int64'},freshness),
 ('records.keyed_observation_value_ages_int',{'rows':'records'},ages),
 ('records.group_temporal_value_exposures_int',{'rows':'records','end':'int64','max_age':'int64'},exposures)]
def cases(i,r):
    vals=[None,False,0,True,1,'0',MIN,MAX,'ж','<>&']
    ticks=[MIN,-2,-1,0,1,2,MAX-1]
    if i<=1:
        d=dict(rows=[{k:r.choice(vals+[[None,False],{'p':MAX}]) for k in 'xy' if r.randrange(2)} for _ in range(15)],field='x')
        return d if i==0 else dict(data=pack(d))
    if i==2:
        channels=['b','a','c'];rows=[dict(channel=c,at=t,value=r.choice([MIN,MAX,0])) for c in channels for t in ticks if r.randrange(2)];r.shuffle(rows)
        return dict(rows=rows,channels=channels,ticks=ticks)
    if i==3:
        keys=['b','a'];sources=['x','y'];rows=[dict(key=k,source=s,at=t,value=r.choice(vals)) for k in keys for s in sources for t in ticks if r.randrange(2)];r.shuffle(rows)
        return dict(rows=rows,keys=keys,sources=sources,cutoff=r.choice(ticks+[MAX]),max_age=r.choice([0,1,MAX]))
    rows=[dict(key=k,at=t,value=r.choice(vals)) for t in ticks for k in 'abc' if r.randrange(2)]
    return dict(rows=rows) if i==4 else dict(rows=rows,end=MAX,max_age=r.choice([1,2,MAX]))
BAD=[
 dict(rows=[],field=''),
 dict(data=dict(field='x',dictionary=[None],codes=[],rows=[])),
 dict(rows=[],channels=['a'],ticks=[1,1]),
 dict(rows=[],keys=['a'],sources=['s'],cutoff=0,max_age=-1),
 dict(rows=[dict(key='a',at=1,value=None),dict(key='a',at=1,value=None)]),
 dict(rows=[dict(key='a',at=1,value=None)],end=1,max_age=1)]
def main():
    p=argparse.ArgumentParser(description=__doc__);p.add_argument("cli",type=Path);p.add_argument("--expected-cli-sha256",required=True)
    a=p.parse_args();cli=a.cli.resolve(strict=True);assert hashlib.sha256(cli.read_bytes()).hexdigest()==a.expected_cli_sha256
    def call(*v):return subprocess.run([str(cli),*map(str,v)],capture_output=True,timeout=20)
    rng=random.Random(1058)
    with tempfile.TemporaryDirectory(prefix="wave20-proof-") as tmp:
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
