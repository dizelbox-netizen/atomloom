"""Verify both exact native DSLs against independent Python enumeration; no live actions."""
import copy,hashlib,json,random,subprocess,sys,tempfile
from pathlib import Path
sys.dont_write_bytecode=True
from oracle import oracle
if not __debug__ or len(sys.argv)!=3:raise SystemExit('usage: python -B check.py /absolute/path/to/atomloom EXPECTED_CLI_SHA256')
cli=Path(sys.argv[1]).resolve(strict=True);assert hashlib.sha256(cli.read_bytes()).hexdigest()==sys.argv[2]
here=Path(__file__).resolve().parent
base=json.loads((here/'input.json').read_text());cases=[]
for suffix in ('','-accelerate','-no-option'):
    x=json.loads((here/f'input{suffix}.json').read_text())
    assert oracle(x)==json.loads((here/f'expected{suffix}.json').read_text());cases.append(x)
assert [r['id'] for r in oracle(base)['shortlist']]==['four-fast']
assert [r['id'] for r in oracle(cases[1])['shortlist']]==['five-fastest']
assert not oracle(cases[2])['shortlist']
tie=copy.deepcopy(base);tie['scenarios'].append(dict(id='four-copy',capacity=4,mobilization=10));cases.append(tie)
assert [r['id'] for r in oracle(tie)['shortlist']]==['four-copy','four-fast']
cases.extend([dict(base,scenarios=list(reversed(base['scenarios']))),dict(base,tasks=[]),dict(base,horizon=0),dict(base,capacity_rate=0,budget=0),dict(base,capacity_rate=(1<<63)-1,scenarios=[dict(id='max',capacity=1,mobilization=0)],budget=(1<<63)-1)])
r=random.Random(1928)
for j in range(12):
    tasks=[dict(duration=r.randrange(1,4),demand=r.randrange(1,4),predecessors=[k for k in range(i) if r.random()<.3]) for i in range(r.randrange(1,5))]
    options=[dict(id=f'plan-{i}',capacity=r.randrange(0,5),mobilization=r.randrange(20)) for i in range(r.randrange(1,6))]
    r.shuffle(options)
    cases.append(dict(base,tasks=tasks,scenarios=options,horizon=6,capacity_rate=r.randrange(100),deadline=r.randrange(7),budget=r.randrange(400)))
bad=[dict(base,scenarios=[]),dict(base,scenarios=base['scenarios']+[base['scenarios'][0]]),dict(base,scenarios=[dict(id=f'x{i}',capacity=2,mobilization=0) for i in range(9)]),dict(base,scenarios=[dict(id='bad',capacity=-1,mobilization=0)]),dict(base,scenarios=[dict(id='bad',capacity=1,mobilization=-1)]),dict(base,scenarios=[dict(id='bad',capacity=True,mobilization=0)]),dict(base,capacity_rate=-1),dict(base,budget=-1),dict(base,deadline=-1),dict(base,horizon=11),dict(base,tasks=[dict(duration=0,demand=1,predecessors=[])]),dict(base,capacity_rate=(1<<63)-1,scenarios=[dict(id='overflow',capacity=2,mobilization=0)]),dict(base,capacity_rate=(1<<63)-1,scenarios=[dict(id='overflow',capacity=1,mobilization=1)])]
def call(*args):return subprocess.run([str(cli),*map(str,args)],stdin=subprocess.DEVNULL,capture_output=True,timeout=45)
with tempfile.TemporaryDirectory() as tmp:
    p=Path(tmp)/'input.json';src=here/'flow.loom';port=here/'flow.loom.json'
    cr=call('compile-text',src);assert cr.returncode==0 and not cr.stderr and json.loads(cr.stdout)==json.loads(port.read_text()),(cr.stdout,cr.stderr)
    for x in cases:
        p.write_text(json.dumps(x));a,b=call('run-text',src,'--input',p),call('run',port,'--input',p)
        assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr,(x,a.stderr,b.stderr)
        assert a.stdout==b.stdout and json.loads(a.stdout)==oracle(x),(x,a.stdout,oracle(x))
    for x in bad:
        p.write_text(json.dumps(x));a,b=call('run-text',src,'--input',p),call('run',port,'--input',p)
        assert a.returncode==b.returncode==1 and not a.stdout and not b.stdout,(x,a.returncode,b.returncode,a.stdout,b.stdout)
print(f'PASS {len(cases)} exact, {len(bad)} whole refusals, text/portable semantic compile equivalence and identical native results')
