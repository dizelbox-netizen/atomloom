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
def gojson(v):
    return json.dumps(v,sort_keys=True,separators=(',',':'),ensure_ascii=False).replace('&','\\u0026').replace('<','\\u003c').replace('>','\\u003e').replace(chr(0x2028),'\\u2028').replace(chr(0x2029),'\\u2029').encode()
def compose(d):
    return [dict(source=a['from'],middle=a['to'],target=b['to']) for a in d['first'] for b in d['second'] if a['to']==b['from']]
def propagate(d):
    out=[]
    for i in range(d['target_count']):
        sources=[r['from'] for r in d['links'] if r['to']==i]
        labels=list(dict.fromkeys(canonical(d['labels'][j]) for j in sources))
        out.append(dict(target_ordinal=i,sources=sources,labels=list(map(json.loads,labels))))
    return out
def batches(d):
    rows=d['rows'];start=0;out=[]
    while start<len(rows):
        end=max(i for i in range(start+1,len(rows)+1) if len(gojson(rows[start:i]))<=d['max_bytes'])
        out.append(dict(start_ordinal=start,end_ordinal=end,json_bytes=len(gojson(rows[start:end])),rows=rows[start:end]));start=end
    return out
def fingerprints(d):
    return [dict(ordinal=i,sha256=hashlib.sha256(b'atomloom:selected-fields:v1\x00'+gojson([dict(field=f,present=f in r,value=r.get(f)) for f in d['fields']])).hexdigest()) for i,r in enumerate(d['rows'])]
def collisions(d):
    keys=[canonical([r[f] for f in d['fields']]) for r in d['rows']]
    return [dict(key=json.loads(k),ordinals=[i for i,v in enumerate(keys) if v==k]) for k in dict.fromkeys(keys) if keys.count(k)>1]
def dependencies(d):
    rows=d['rows'];keys=[canonical([r[f] for f in d['determinants']]) for r in rows];vals=[canonical([r[f] for f in d['dependents']]) for r in rows];out=[]
    for k in dict.fromkeys(keys):
        ords=[i for i,v in enumerate(keys) if v==k];i=ords[0]
        out.append(dict(determinant=json.loads(k),first_dependent=json.loads(vals[i]),first_ordinal=i,first_conflict_ordinal=next((j for j in ords if vals[j]!=vals[i]),None),count=len(ords),distinct_dependents=len({vals[j] for j in ords})))
    return out
OPS=[
 ('records.compose_ordinal_lineage',{'first':'records','second':'records','source_count':'int64','middle_count':'int64','target_count':'int64'},compose),
 ('records.propagate_lineage_labels',{'labels':'array','links':'records','target_count':'int64'},propagate),
 ('records.partition_json_byte_batches',{'rows':'records','max_bytes':'int64'},batches),
 ('records.fingerprint_selected_fields',{'rows':'records','fields':'array'},fingerprints),
 ('records.find_compound_key_collisions',{'rows':'records','fields':'array'},collisions),
 ('records.profile_functional_dependencies',{'rows':'records','determinants':'array','dependents':'array'},dependencies)]
def cases(i,r):
    def edges(a,b):return [{'from':x,'to':y} for x,y in r.sample([(x,y) for x in range(a) for y in range(b)],r.randrange(a*b+1))]
    vals=[None,False,0,True,1,'0',MIN,MAX,'ж','<>&','\n']
    if i==0:return dict(first=edges(5,4),second=edges(4,6),source_count=5,middle_count=4,target_count=6)
    if i==1:return dict(labels=[r.choice(vals) for _ in range(5)],links=edges(5,6),target_count=6)
    if i in (2,3):
        rows=[{k:r.choice(vals+[[0,False],{'x':'<'}]) for k in 'ab' if r.randrange(2)} for _ in range(15)]
        if i==2:return dict(rows=rows,max_bytes=max(len(gojson([x])) for x in rows)+r.randrange(40))
        return dict(rows=rows,fields=['b','a'])
    rows=[dict(a=r.choice(vals),b=r.choice(vals),c=r.choice(vals[:4])) for _ in range(20)]
    if i==4:return dict(rows=rows,fields=['a','c'])
    return dict(rows=rows,determinants=['c'],dependents=['a','b'])
BAD=[
 dict(first=[{'from':1,'to':0}],second=[],source_count=1,middle_count=1,target_count=1),
 dict(labels=[{}],links=[],target_count=0),
 dict(rows=[dict(x='a')],max_bytes=4),
 dict(rows=[],fields=['x','x']),
 dict(rows=[{}],fields=['x']),
 dict(rows=[],determinants=['x'],dependents=['x'])]
def main():
    p=argparse.ArgumentParser(description=__doc__);p.add_argument("cli",type=Path);p.add_argument("--expected-cli-sha256",required=True)
    a=p.parse_args();cli=a.cli.resolve(strict=True);assert hashlib.sha256(cli.read_bytes()).hexdigest()==a.expected_cli_sha256
    def call(*v):return subprocess.run([str(cli),*map(str,v)],capture_output=True,timeout=20)
    rng=random.Random(1029)
    with tempfile.TemporaryDirectory(prefix="wave19-proof-") as tmp:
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
