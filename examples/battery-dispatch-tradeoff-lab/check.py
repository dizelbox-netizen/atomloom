"""Compare exact native outputs in both DSLs and saved workspace runs against a tiny brute oracle."""
import copy,hashlib,json,random,subprocess,sys,tempfile
from pathlib import Path
sys.dont_write_bytecode=True
from oracle import oracle
if not __debug__ or len(sys.argv)!=3:raise SystemExit('usage: python -B check.py /absolute/path/to/atomloom EXPECTED_CLI_SHA256')
cli=Path(sys.argv[1]).resolve(strict=True);assert hashlib.sha256(cli.read_bytes()).hexdigest()==sys.argv[2]
here=Path(__file__).resolve().parent
base=json.loads((here/'input.json').read_text());cases=[];saved=[]
for suffix in ('','-tight','-abstain','-endpoint','-signed'):
    ip=here/f'input{suffix}.json';ep=here/f'expected{suffix}.json';wp=here/f'workspace{suffix}.json'
    x=json.loads(ip.read_text());expected=json.loads(ep.read_text());w=json.loads(wp.read_text())
    assert oracle(x)==expected
    assert w==dict(format='atomloom.studio.workspace',version=1,formula=(here/'flow.loom').read_text(),inputs=ip.read_text())
    cases.append(x);saved.append((wp,expected))
assert [x['id'] for x in oracle(cases[0])['shortlist']]==['one','two']
assert [x['id'] for x in oracle(cases[1])['shortlist']]==['one']
assert not oracle(cases[2])['shortlist']
assert [x['id'] for x in oracle(cases[3])['infeasible']]==['rate-zero']
assert any(x['operating_cost']<0 for x in oracle(cases[4])['feasible'])
def option(id,capacity,max_change,fixed_cost):return dict(id=id,capacity=capacity,max_change=max_change,fixed_cost=fixed_cost)
def put(**kw):return dict(copy.deepcopy(base),**kw)
M=2**63-1;L=-2**63
cases.extend([put(scenarios=list(reversed(base['scenarios']))),
              put(scenarios=base['scenarios']+[option('one-tie',1,1,4)]),
              put(demand=[],prices=[],initial=0,terminal=0),
              put(demand=[],prices=[],initial=0,terminal=1,scenarios=[option('empty-no',1,1,0)]),
              put(terminal=1,scenarios=[option('no-charge',1,0,0)]),
              put(demand=[1],prices=[L],scenarios=[option('signed-min',0,0,0)],fixed_budget=0,total_budget=0),
              put(demand=[1],prices=[M],scenarios=[option('signed-max',0,0,0)],fixed_budget=0,total_budget=M)])
r=random.Random(1948)
for j in range(14):
    t=r.randrange(0,6);initial=r.randrange(0,3);terminal=r.randrange(0,3)
    variants=[option('v'+str(i),r.randrange(max(initial,terminal),5),r.randrange(0,5),r.randrange(0,30)) for i in range(r.randrange(1,7))]
    r.shuffle(variants)
    cases.append(put(demand=[r.randrange(0,6) for _ in range(t)],prices=[r.randrange(-5,10) for _ in range(t)],initial=initial,terminal=terminal,scenarios=variants,fixed_budget=r.randrange(0,30),total_budget=r.randrange(0,60)))
bad=[put(scenarios=[]),put(scenarios=base['scenarios']+[base['scenarios'][0]]),put(scenarios=[option(str(i),1,1,1) for i in range(9)]),
     put(fixed_budget=-1),put(total_budget=-1),
     put(scenarios=[option('bad',1,1,-1)]),put(scenarios=[option('bad',13,1,0)]),put(scenarios=[option('bad',1,13,0)]),
     put(scenarios=[option('bad',True,1,0)]),put(scenarios=[option('bad',-1,1,0)]),put(scenarios=[option('bad',1,-1,0)]),
     put(initial=-1),put(terminal=4),put(demand=[1],prices=[]),put(demand=[-1],prices=[0]),put(demand=[1],prices=[1.5]),
     put(demand=[1]*13,prices=[1]*13),put(demand=[M],prices=[2],scenarios=[option('overflow-operating',0,0,0)]),
     put(demand=[1],prices=[M],scenarios=[option('overflow-total',0,0,1)]),
     put(scenarios=[dict(id=1,capacity=1,max_change=1,fixed_cost=0)]),
     put(scenarios=[dict(id='missing-rate',capacity=1,fixed_cost=0)])]
def call(*args):return subprocess.run([str(cli),*map(str,args)],stdin=subprocess.DEVNULL,capture_output=True,timeout=45)
with tempfile.TemporaryDirectory() as tmp:
    p=Path(tmp)/'input.json';src=here/'flow.loom';port=here/'flow.loom.json'
    cr=call('compile-text',src); assert cr.returncode==0 and not cr.stderr and json.loads(cr.stdout)==json.loads(port.read_text()),(cr.stdout,cr.stderr)
    for x in cases:
        p.write_text(json.dumps(x));a,b=call('run-text',src,'--input',p),call('run',port,'--input',p)
        assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr,(x,a.stderr,b.stderr)
        assert a.stdout==b.stdout and json.loads(a.stdout)==oracle(x),(x,a.stdout,oracle(x))
    for x in bad:
        p.write_text(json.dumps(x));a,b=call('run-text',src,'--input',p),call('run',port,'--input',p)
        assert a.returncode==b.returncode==1 and not a.stdout and not b.stdout,(x,a.returncode,b.returncode,a.stdout,b.stdout)
    plans=set()
    for wp,want in saved:
        h=hashlib.sha256(wp.read_bytes()).hexdigest()
        c=call('check-workspace',wp,'--expect-workspace',h)
        assert c.returncode==0 and not c.stderr,(wp,c.stderr)
        pin=json.loads(c.stdout)['plan_hash'];plans.add(pin)
        r=call('run-workspace',wp,'--expect-plan',pin,'--expect-workspace',h)
        assert r.returncode==0 and not r.stderr and json.loads(r.stdout)==want,(wp,r.stdout,r.stderr)
        for wrong in (call('run-workspace',wp,'--expect-plan','0'*64,'--expect-workspace',h),call('run-workspace',wp,'--expect-plan',pin,'--expect-workspace','0'*64)):
            assert wrong.returncode!=0 and not wrong.stdout
        assert hashlib.sha256(wp.read_bytes()).hexdigest()==h
    assert len(plans)==1
print(f'PASS {len(cases)} exact, {len(bad)} whole refusals both DSL, {len(saved)} byte-pinned workspaces plus stale-plan/hash refusals')
