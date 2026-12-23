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
def diff(d):
    other={r['key']:set(r['members']) for r in d['after']};out=[]
    for r in d['before']:
        a=set(r['members']);b=other[r['key']]
        if a!=b:out.append(dict(key=r['key'],added=sorted(b-a),removed=sorted(a-b)))
    return out
def apply(d):
    deltas={r['key']:r for r in d['deltas']};out=[]
    for r in d['base']:
        delta=deltas.get(r['key'],dict(added=[],removed=[]))
        out.append(dict(key=r['key'],members=sorted((set(r['members'])-set(delta['removed']))|set(delta['added']))))
    return out
def cross(d):
    from collections import Counter
    keys=[(canonical(r[d['row_field']]),canonical(r[d['column_field']])) for r in d['rows']]
    return [dict(row=json.loads(a),column=json.loads(b),count=n) for (a,b),n in Counter(keys).items()]
def windows(d):
    for i,row in enumerate(d['rows']):
        yield i,[(j,r[d['value_field']]) for j,r in enumerate(d['rows'][:i+1]) if r[d['group_field']]==row[d['group_field']]][-d['width']:]
def extrema(d):
    out=[]
    for i,w in windows(d):
        m=min(w,key=lambda x:x[1]);M=max(w,key=lambda x:x[1])
        out.append(dict(ordinal=i,min=m[1],max=M[1],min_ordinal=m[0],max_ordinal=M[0],window_count=len(w)))
    return out
def changes(d):
    return [dict(ordinal=i,change_count=sum(canonical(a[1])!=canonical(b[1]) for a,b in zip(w,w[1:])),window_count=len(w)) for i,w in windows(d)]
def coalesce(d):
    # Independent connected-component union by pairwise touching/overlapping edges.
    rows=d['intervals'];todo=set(range(len(rows)));out=[]
    while todo:
        seen={min(todo)}
        while True:
            more={j for j in todo if any(rows[i]['key']==rows[j]['key'] and rows[i]['start']<=rows[j]['end'] and rows[j]['start']<=rows[i]['end'] for i in seen)}
            if more==seen:break
            seen=more
        todo-=seen
        out.append(dict(key=rows[min(seen)]['key'],start=min(rows[i]['start'] for i in seen),end=max(rows[i]['end'] for i in seen),ordinals=sorted(seen)))
    return sorted(out,key=lambda x:(x['key'],x['start']))
OPS=[
 ('records.diff_membership_sets',{'before':'records','after':'records'},diff),
 ('records.apply_membership_deltas',{'base':'records','deltas':'records'},apply),
 ('records.cross_tabulate_scalars',{'rows':'records','row_field':'string','column_field':'string'},cross),
 ('records.group_rolling_extrema_int',{'rows':'records','group_field':'string','value_field':'string','width':'int64'},extrema),
 ('records.group_rolling_change_count',{'rows':'records','group_field':'string','value_field':'string','width':'int64'},changes),
 ('records.group_coalesce_intervals_int',{'intervals':'records'},coalesce)]
def cases(i,r):
    vals=[None,False,0,True,1,'0',MIN,MAX]
    def sets():return [dict(key=k,members=r.sample(list('wxyz'),r.randrange(5))) for k in 'abc']
    a,b=sets(),sets();r.shuffle(b)
    if i==0:return dict(before=a,after=b)
    if i==1:return dict(base=a,deltas=diff(dict(before=a,after=b)))
    if i==2:return dict(rows=[dict(r=r.choice(vals),c=r.choice(vals)) for _ in range(20)],row_field='r',column_field='c')
    if i in (3,4):return dict(rows=[dict(g=r.choice('abc'),v=r.choice([MIN,MAX,-1,0,1] if i==3 else vals)) for _ in range(20)],group_field='g',value_field='v',width=r.randrange(1,7))
    return dict(intervals=[dict(key=r.choice('abc'),**dict(zip(['start','end'],sorted(r.sample([MIN,MAX,-2,-1,0,1,2],2))))) for _ in range(12)])
BAD=[
 dict(before=[dict(key='a',members=['x','x'])],after=[]),
 dict(base=[dict(key='a',members=['x'])],deltas=[dict(key='a',added=['x'],removed=[])]),
 dict(rows=[dict(r=None)],row_field='r',column_field='c'),
 dict(rows=[dict(g='a',v=True)],group_field='g',value_field='v',width=1),
 dict(rows=[dict(g='a')],group_field='g',value_field='v',width=1),
 dict(intervals=[dict(key='a',start=2,end=2)])]
def main():
    p=argparse.ArgumentParser(description=__doc__);p.add_argument("cli",type=Path);p.add_argument("--expected-cli-sha256",required=True)
    a=p.parse_args();cli=a.cli.resolve(strict=True);assert hashlib.sha256(cli.read_bytes()).hexdigest()==a.expected_cli_sha256
    def call(*v):return subprocess.run([str(cli),*map(str,v)],capture_output=True,timeout=20)
    rng=random.Random(938)
    with tempfile.TemporaryDirectory(prefix="wave15-proof-") as tmp:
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
