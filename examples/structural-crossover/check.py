"""Independent native synthetic graph and arithmetic oracle; explicit CLI only."""
import hashlib
import json
from pathlib import Path
import subprocess
import sys
import tempfile

root = Path(__file__).resolve().parent
binary = Path(sys.argv[1]).resolve(strict=True)
sha = lambda b: hashlib.sha256(b).hexdigest()
assert sha(binary.read_bytes()) == sys.argv[2]

def run(*args, code=0):
    p = subprocess.run([binary, *args], stdin=subprocess.DEVNULL, capture_output=True, timeout=30)
    assert p.returncode == code, (p.returncode,p.stderr)
    if code:
        assert not p.stdout
        return None
    assert not p.stderr, p.stderr
    return json.loads(p.stdout)

r,d = root/'receiver.loom', root/'donor.loom'
rc,dc = run('contract-text',r),run('contract-text',d)
allow = ['integer.add@1.0.0','integer.multiply@1.0.0']
request = dict(schema=1,receiver_plan=rc['plan_hash'],donor_plan=dc['plan_hash'],
    receiver_contract=dict(description='synthetic receiver',inputs={'x':'int64'},outputs={'result':'int64','independent':'int64'},allow=allow),
    donor_contract=dict(description='synthetic donor',inputs={'u':'int64','v':'int64'},outputs={'result':'int64','ignored':'int64'},allow=allow),
    target='target',donor_output='result',bindings={'u':'steps.cross_1','v':'inputs.x'})
with tempfile.TemporaryDirectory() as tmp:
    p=Path(tmp);q=p/'request.json';out=p/'child.json';sample=p/'input.json'
    q.write_text(json.dumps(request),encoding='utf-8')
    argv=['structural-crossover',r,'--expect-receiver',sha(r.read_bytes()),'--donor',d,'--expect-donor',sha(d.read_bytes()),'--request',q,'--expect-request',sha(q.read_bytes()),'--out',out]
    report=run(*argv)
    assert report['status']=='unscored_crossover'
    raw=out.read_bytes();assert raw==report['formula_json'].encode() and sha(raw)==report['formula_sha256']
    assert report['imported']=={'a':'cross_2','b':'cross_3','root':'target'}
    assert report['retained']==['cross_1','keep','main'] and report['removed']==['obsolete','target'] and report['excluded_donor']==['unrelated']
    child=json.loads(raw);assert [s['id'] for s in child['steps']]==['cross_1','cross_2','cross_3','target','main','keep']
    assert child['inputs']=={'x':'int64'} and child['outputs']=={'result':{'ref':'steps.main'},'independent':{'ref':'steps.keep'}}
    assert run('contract',out)['plan_hash']==report['plan_sha256']
    run(*argv,code=1);assert out.read_bytes()==raw
    for index in (3,7,11):
        args=argv.copy();args[index]='0'*64;args[-1]=p/'refused.json';run(*args,code=1);assert not args[-1].exists()
    # Explicit executions only after preparation. Separate synthetic sets;
    # not a claim of independence, provenance or frozen statistical holdout.
    for cases in ([-12,-4,-1,0,4,12],[-97,-11,1,7,51]):
        for x in cases:
            sample.write_text(json.dumps({'x':x}),encoding='utf-8')
            observed=run('run',out,'--input',sample)
            parent=run('run-text',r,'--input',sample)
            assert observed=={'result':(x-1)*(x+4)*3,'independent':x+8},(x,observed)
            assert parent=={'result':(2*x+3)*3,'independent':x+8},(x,parent)
print('PASS native structural crossover: exact graph, pins/no-overwrite, 11 independent arithmetic comparisons after prepare')
