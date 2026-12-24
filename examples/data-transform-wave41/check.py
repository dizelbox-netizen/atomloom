"""Independent exact survey weight and descriptive experiment evidence oracle."""
import argparse
from fractions import Fraction
import hashlib
import json
from pathlib import Path
import random
import subprocess
import tempfile
MIN,MAX=-(1<<63),(1<<63)-1
def wire(v):v=Fraction(v);return dict(numerator=str(v.numerator),denominator=str(v.denominator))
def weights(d):
    out=[]
    for r in d['target']:
        n=sum(x['stratum']==r['stratum'] for x in d['sample'])
        out.append(dict(**r,sample_count=n,weight=wire(Fraction(r['population'],n)) if n else None,status='covered' if n else 'uncovered'))
    return out
def standardize(d):
    rows=d['rows'];t={r['stratum']:r['population'] for r in d['target']};out=[]
    for g in dict.fromkeys(r['group'] for r in rows):
        means={k:[r['value'] for r in rows if r['group']==g and r['stratum']==k] for k in t};missing=[k for k in t if not means[k]]
        out.append(dict(group=g,missing_strata=missing,mean=None if missing else wire(sum(Fraction(sum(means[k])*t[k],len(means[k])*sum(t.values())) for k in t))))
    return out
def decompose(d):
    l,r=d['left'],d['right'];out=[];comp=Fraction(0);within=Fraction(0)
    for k in dict.fromkeys(x['stratum'] for x in l):
        a=[x['value'] for x in l if x['stratum']==k];b=[x['value'] for x in r if x['stratum']==k]
        pl,pr=Fraction(len(a),len(l)),Fraction(len(b),len(r));ml,mr=Fraction(sum(a),len(a)),Fraction(sum(b),len(b))
        # symmetric decomposition is average of the two distinct reference paths.
        c=((pr-pl)*mr+(pr-pl)*ml)/2;w=(pr*(mr-ml)+pl*(mr-ml))/2;comp+=c;within+=w
        out.append(dict(stratum=k,left_share=wire(pl),right_share=wire(pr),left_mean=wire(ml),right_mean=wire(mr),composition=wire(c),within=wire(w)))
    lm=Fraction(sum(x['value'] for x in l),len(l));rm=Fraction(sum(x['value'] for x in r),len(r));assert comp+within==rm-lm
    return dict(left_mean=wire(lm),right_mean=wire(rm),gap=wire(rm-lm),composition=wire(comp),within=wire(within),strata=out)
def ess(d):
    out=[]
    for k in dict.fromkeys(r['key'] for r in d['rows']):
        ws=[r['weight'] for r in d['rows'] if r['key']==k];s=sum(ws);sq=sum(x*x for x in ws)
        out.append(dict(key=k,count=len(ws),weight_sum=str(s),weight_square_sum=str(sq),effective_size=wire(Fraction(s*s,sq)) if sq else None))
    return out
def balance(d):
    l,r=d['left'],d['right'];out=[]
    for k in dict.fromkeys(x['category'] for x in l+r):
        a=[x['weight'] for x in l if x['category']==k];b=[x['weight'] for x in r if x['category']==k]
        lp=Fraction(sum(a),sum(x['weight'] for x in l));rp=Fraction(sum(b),sum(x['weight'] for x in r))
        out.append(dict(category=k,left_present=bool(a),right_present=bool(b),left_share=wire(lp),right_share=wire(rp),difference=wire(rp-lp)))
    return out
def allocate(d):
    rows=d['sample'];a=[0]*len(rows)
    for t in d['target']:
        group=[(i,r['weight']) for i,r in enumerate(rows) if r['stratum']==t['stratum']]
        quotas=[(i,Fraction(t['population']*w,sum(v for j,v in group))) for i,w in group]
        for i,q in quotas:a[i]=q.numerator//q.denominator
        n=t['population']-sum(a[i] for i,q in quotas)
        for i,q in sorted(quotas,key=lambda z:(-(z[1]-int(z[1])),z[0]))[:n]:a[i]+=1
        assert sum(a[i] for i,q in quotas)==t['population']
    return [dict(ordinal=i,stratum=r['stratum'],allocated=a[i]) for i,r in enumerate(rows)]
OPS=[
 ('records.build_poststratification_weights_int',{'sample':'records','target':'records'},weights),
 ('records.standardize_stratum_group_means_int',{'rows':'records','target':'records'},standardize),
 ('records.decompose_stratum_group_mean_gap_int',{'left':'records','right':'records'},decompose),
 ('records.compute_weighted_effective_sample_size_int',{'rows':'records'},ess),
 ('records.compare_weighted_category_balance_int',{'left':'records','right':'records'},balance),
 ('records.allocate_poststratified_integer_weights_int',{'sample':'records','target':'records'},allocate)]
def cases(i,r):
    keys=list('abc')[:r.randrange(1,4)];vals=[MIN,MAX,-1,0,1];ws=[0,1,2,MAX];t=[dict(stratum=k,population=r.choice([1,3,MAX])) for k in keys]
    if i==0:return dict(sample=[dict(stratum=r.choice(keys)) for j in range(r.randrange(10))],target=t)
    if i==1:return dict(rows=[dict(group=r.choice('xy'),stratum=r.choice(keys),value=r.choice(vals)) for j in range(r.randrange(10))],target=t)
    if i==2:
        def side():return [dict(stratum=k,value=r.choice(vals)) for k in keys]+[dict(stratum=r.choice(keys),value=r.choice(vals)) for j in range(r.randrange(8))]
        return dict(left=side(),right=side())
    if i==3:return dict(rows=[dict(key=r.choice(keys),weight=r.choice(ws)) for j in range(r.randrange(12))])
    if i==4:
        def side():return [dict(category=r.choice(keys),weight=1)]+[dict(category=r.choice(keys),weight=r.choice(ws)) for j in range(r.randrange(12))]
        return dict(left=side(),right=side())
    return dict(target=t,sample=[dict(stratum=k,weight=r.choice(ws[1:])) for k in keys]+[dict(stratum=r.choice(keys),weight=r.choice(ws)) for j in range(r.randrange(12))])
T=[dict(stratum='s',population=1)]
BAD=[dict(sample=[dict(stratum='z')],target=T),dict(rows=[dict(group='g',stratum='z',value=1)],target=T),dict(left=[dict(stratum='s',value=1)],right=[dict(stratum='z',value=2)]),dict(rows=[dict(key='g',weight=-1)]),dict(left=[dict(category='a',weight=0)],right=[dict(category='a',weight=1)]),dict(sample=[dict(stratum='s',weight=0)],target=T)]
def main():
    p=argparse.ArgumentParser(description=__doc__);p.add_argument("cli",type=Path);p.add_argument("--expected-cli-sha256",required=True)
    a=p.parse_args();cli=a.cli.resolve(strict=True);assert hashlib.sha256(cli.read_bytes()).hexdigest()==a.expected_cli_sha256
    def call(*v):return subprocess.run([str(cli),*map(str,v)],capture_output=True,timeout=20)
    rng=random.Random(1718)
    with tempfile.TemporaryDirectory(prefix="wave41-proof-") as tmp:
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
