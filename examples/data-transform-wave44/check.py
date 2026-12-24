"""Independent exact set-based multilabel audit oracle (synthetic data only)."""
import argparse
from collections import Counter
from itertools import combinations
import hashlib
import json
from pathlib import Path
import random
import subprocess
import tempfile

def ordered(vocabulary, labels):
    return [x for x in vocabulary if x in labels]

def transformed(d):
    return [(r['id'], set(r['actual']), set(r['predicted'])) for r in d['rows']]

def comparisons(d):
    return [dict(id=i, correct_labels=ordered(d['vocabulary'],a&p),missing_labels=ordered(d['vocabulary'],a-p),spurious_labels=ordered(d['vocabulary'],p-a),actual_count=len(a),predicted_count=len(p),exact_match=a==p) for i,a,p in transformed(d)]

def confusion(d):
    out=[]
    for label in d['vocabulary']:
        counts=Counter((label in a,label in p) for _,a,p in transformed(d))
        out.append(dict(label=label,true_positive=counts[True,True],false_positive=counts[False,True],false_negative=counts[True,False],true_negative=counts[False,False]))
    return out

def patterns(d):
    groups=Counter((frozenset(a-p),frozenset(p-a)) for _,a,p in transformed(d))
    return [dict(missing_labels=ordered(d['vocabulary'],a),spurious_labels=ordered(d['vocabulary'],p),count=n) for (a,p),n in groups.items()]

def cardinalities(d):
    groups=Counter((len(a),len(p)) for _,a,p in transformed(d))
    return [dict(actual_count=a,predicted_count=p,count=n) for (a,p),n in groups.items()]

def cooccurrence(d):
    out=[]
    for left,right in combinations(d['vocabulary'],2):
        pair={left,right}
        counts=Counter((pair<=a,pair<=p) for _,a,p in transformed(d))
        out.append(dict(left=left,right=right,actual_rows=counts[True,False]+counts[True,True],predicted_rows=counts[False,True]+counts[True,True],both_rows=counts[True,True]))
    return out

def exclusivity(d):
    out=[]
    for i,a,p in transformed(d):
        for c in d['constraints']:
            s={c['left'],c['right']}
            va,vp=s<=a,s<=p
            if va or vp:
                out.append(dict(id=i,**c,actual_violation=va,predicted_violation=vp))
    return out

COMMON={'rows':'records','vocabulary':'array'}
OPS=[
 ('records.compare_multilabel_prediction_rows_int',COMMON,comparisons),
 ('records.group_multilabel_confusion_counts_int',COMMON,confusion),
 ('records.group_multilabel_error_patterns_int',COMMON,patterns),
 ('records.group_multilabel_cardinality_profiles_int',COMMON,cardinalities),
 ('records.group_multilabel_pair_cooccurrence_int',COMMON,cooccurrence),
 ('records.audit_multilabel_exclusivity_constraints_int',dict(COMMON,constraints='records'),exclusivity)]

def test_case(i,j,rng):
    if j==0:
        d=dict(vocabulary=['зима','b','a','unobserved'],rows=[dict(id='2',actual=['b','a'],predicted=['a','зима']),dict(id='1',actual=['a'],predicted=['a']),dict(id='0',actual=[],predicted=['b']),dict(id='3',actual=['a','b'],predicted=['зима','a'])])
        constraints=[dict(left='a',right='b'),dict(left='зима',right='a')]
    elif j==1:
        d=dict(vocabulary=[],rows=[dict(id='empty',actual=[],predicted=[])])
        constraints=[]
    elif j==2:
        d=dict(vocabulary=['a','b'],rows=[])
        constraints=[dict(left='b',right='a')]
    elif j==3:
        v=[str(k) for k in range(64)]
        d=dict(vocabulary=v,rows=[dict(id='bit63',actual=['63','0'],predicted=['63','1']),dict(id='all',actual=list(reversed(v)),predicted=v)])
        constraints=[dict(left='63',right='0')]
    else:
        v=rng.sample(['a','b','c','d','e','f','🍊','п'],rng.randrange(9));rows=[]
        for k in range(rng.randrange(13)):
            a=rng.sample(v,rng.randrange(len(v)+1));p=rng.sample(v,rng.randrange(len(v)+1));rows.append(dict(id=str(k),actual=a,predicted=p))
        rng.shuffle(rows)
        d=dict(vocabulary=v,rows=rows)
        pairs=list(combinations(v,2));rng.shuffle(pairs)
        constraints=[dict(left=x,right=y) for x,y in pairs[:rng.randrange(len(pairs)+1)]]
    if i==5:d['constraints']=constraints
    return d

def bad_cases(i):
    good=dict(vocabulary=['a','b'],rows=[dict(id='id',actual=['a'],predicted=['b'])])
    variants=[
        dict(good,vocabulary=['a','a']),
        dict(good,rows=[dict(id='id',actual=['a','a'],predicted=['b'])]),
        dict(good,rows=[dict(id='id',actual=['missing'],predicted=['b'])]),
        dict(good,rows=good['rows']*2),
        dict(good,rows=[dict(id='bad',actual='a',predicted=['b'])]),
        dict(good,rows=[dict(id='id',actual=[],predicted=[],unknown=1)]),
        dict(good,vocabulary=[str(k) for k in range(65)],rows=[]),
        dict(good,rows=[dict(id=str(k),actual=[],predicted=[]) for k in range(513)]),
    ]
    if i==5:
        variants=[dict(v,constraints=[]) for v in variants]
        variants.extend([dict(good,constraints=[dict(left='a',right='a')]),dict(good,constraints=[dict(left='a',right='b'),dict(left='b',right='a')]),dict(good,constraints=[dict(left='a',right='missing')])])
    return variants

def main():
    parser=argparse.ArgumentParser(description=__doc__)
    parser.add_argument('cli',type=Path)
    parser.add_argument('--expected-cli-sha256',required=True)
    a=parser.parse_args()
    cli=a.cli.resolve(strict=True)
    assert hashlib.sha256(cli.read_bytes()).hexdigest()==a.expected_cli_sha256
    def call(*v):
        return subprocess.run([str(cli),*map(str,v)],capture_output=True,timeout=20)
    rng=random.Random(1838)
    with tempfile.TemporaryDirectory(prefix='wave44-proof-') as tmp:
        t=Path(tmp);src=t/'proof.loom';canonical=t/'proof.json';data=t/'input.json'
        for i,(name,ports,oracle) in enumerate(OPS):
            src.write_text('loom 1;\nformula proof;\n'+''.join(f'input {k}: {v};\n' for k,v in ports.items())+
                f'let result = {name}@1.0.0('+','.join(f'{k}=$inputs.{k}' for k in ports)+');\noutput result=$steps.result;\n')
            compiled=call('compile-text',src)
            assert compiled.returncode==0,compiled.stderr
            canonical.write_bytes(compiled.stdout)
            for j in range(25):
                d=test_case(i,j,rng)
                data.write_text(json.dumps(d,ensure_ascii=False,separators=(',',':')))
                x,y=call('run-text',src,'--input',data),call('run',canonical,'--input',data)
                assert x.returncode==y.returncode==0 and not x.stderr and not y.stderr,(name,d,x.stderr,y.stderr)
                assert x.stdout==y.stdout and json.loads(x.stdout)=={'result':oracle(d)},(name,d,x.stdout,oracle(d))
            bad=bad_cases(i)
            for d in bad:
                data.write_text(json.dumps(d,ensure_ascii=False,separators=(',',':')))
                x,y=call('run-text',src,'--input',data),call('run',canonical,'--input',data)
                assert x.returncode==y.returncode==1 and not x.stdout and not y.stdout,(name,d,x.returncode,y.returncode,x.stdout,y.stdout)
            print(f'{name} PASS 25 exact/{len(bad)} whole refusals both DSL')

if __name__=='__main__':
    main()
