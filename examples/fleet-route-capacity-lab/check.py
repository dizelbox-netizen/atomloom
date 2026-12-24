"""Independent route-set enumeration, dual-DSL and byte-pinned Workspace checker."""
import copy,hashlib,json,random,subprocess,sys,tempfile
from pathlib import Path
sys.dont_write_bytecode=True
from oracle import oracle
if not __debug__ or len(sys.argv)!=3:raise SystemExit("usage: python -B check.py CLI EXPECTED_CLI_SHA256")
cli=Path(sys.argv[1]).resolve(strict=True);assert hashlib.sha256(cli.read_bytes()).hexdigest()==sys.argv[2]
here=Path(__file__).resolve().parent
base=json.loads((here/'input.json').read_text());cases=[];saved=[]
for suffix in ('','-tight-fixed','-route-limit','-abstain','-unserved','-asymmetric'):
    ip=here/f'input{suffix}.json';ep=here/f'expected{suffix}.json';wp=here/f'workspace{suffix}.json'
    x=json.loads(ip.read_text());y=json.loads(ep.read_text())
    assert oracle(x)==y
    assert json.loads(wp.read_text())==dict(format='atomloom.studio.workspace',version=1,formula=(here/'flow.loom').read_text(),inputs=ip.read_text())
    cases.append(x);saved.append((wp,y))
assert [r['id'] for r in oracle(cases[0])['shortlist']]==['one-truck','two-vans']
assert [r['id'] for r in oracle(cases[1])['shortlist']]==['two-vans']
assert [r['id'] for r in oracle(cases[2])['shortlist']]==['one-truck']
assert not oracle(cases[3])['shortlist'] and not oracle(cases[4])['feasible']
assert oracle(cases[5])['feasible']!=oracle(cases[0])['feasible']
M=2**63-1
def put(**kw):return dict(copy.deepcopy(base),**kw)
def option(id,capacity,vehicle_count,reservation_per_vehicle,mobilization,cost_per_route_unit=1):
    return dict(id=id,capacity=capacity,vehicle_count=vehicle_count,reservation_per_vehicle=reservation_per_vehicle,mobilization=mobilization,cost_per_route_unit=cost_per_route_unit)
def change(**kw):return dict(copy.deepcopy(base['scenarios'][0]),**kw)
def singleton(op,costs=[[0,1],[2,0]],demand=1,**kw):
    return put(customer_ids=['single'],demands=[demand],costs=costs,scenarios=[op],**kw)
ties=copy.deepcopy(base['scenarios'][0]);ties['id']='one-truck-tie'
cases.extend([put(scenarios=list(reversed(base['scenarios']))),put(scenarios=base['scenarios']+[ties]),
    put(costs=[[0]*5 for _ in range(5)]),put(scenarios=[option('zero-fleet',2,0,1,0)]),
    singleton(option('zero-load',0,1,0,0),demand=0),
    singleton(option('maximum-exact',1,1,0,0),costs=[[0,M],[0,0]],fixed_budget=0,total_budget=M,max_route_units=M),
    put(customer_ids=['huge','one'],demands=[M,1],costs=[[0,1,2],[1,0,1],[2,1,0]],scenarios=[option('one',M,1,0,0),option('two',M,2,0,0)]),
    put(scenarios=[option('rate-zero',8,1,2,0,0)])])
r=random.Random(1950)
for _ in range(14):
    n=r.randrange(1,6);labels=[f'label-{i}' for i in range(n)];r.shuffle(labels);opts=[]
    for j in range(r.randrange(1,6)):opts.append(option(f'option-{j}',r.randrange(0,9),r.randrange(0,5),r.randrange(0,12),r.randrange(0,9),r.randrange(0,4)))
    r.shuffle(opts);cases.append(put(customer_ids=labels,demands=[r.randrange(0,6) for _ in labels],costs=[[r.randrange(0,15) for _ in range(n+1)] for _ in range(n+1)],scenarios=opts,fixed_budget=r.randrange(0,30),total_budget=r.randrange(0,90),max_route_units=r.randrange(0,70)))
bad=[put(customer_ids=[]),put(customer_ids=['A']*4),put(customer_ids=['A','B','C',False]),put(customer_ids=[str(i) for i in range(8)]),put(demands=[2,2,2]),put(demands=[-1,2,2,2]),put(demands=[True,2,2,2]),
     put(costs=[[0,1],[1,0]]),put(costs=[[-1]*5 for _ in range(5)]),put(costs=[[1.5]*5 for _ in range(5)]),
     put(scenarios=[]),put(scenarios=base['scenarios']+[base['scenarios'][0]]),put(scenarios=[dict(base['scenarios'][0],id=str(i)) for i in range(9)]),
     put(fixed_budget=-1),put(total_budget=-1),put(max_route_units=-1),put(scenarios=[change(capacity=-1)]),put(scenarios=[change(vehicle_count=8)]),
     put(scenarios=[change(reservation_per_vehicle=-1)]),put(scenarios=[change(mobilization=-1)]),put(scenarios=[change(cost_per_route_unit=-1)]),
     put(scenarios=[change(vehicle_count=2,reservation_per_vehicle=M)]),put(scenarios=[change(reservation_per_vehicle=M,mobilization=1)]),
     singleton(option('overflow-route',1,1,0,0),costs=[[0,M],[M,0]]),
     singleton(option('overflow-operating',1,1,0,0,2),costs=[[0,M],[0,0]]),
     singleton(option('overflow-total',1,1,1,0),costs=[[0,M],[0,0]]),
     put(scenarios=[change(id=42)])]
def call(*args):return subprocess.run([str(cli),*map(str,args)],stdin=subprocess.DEVNULL,capture_output=True,timeout=60)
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
    pins=set()
    for wp,want in saved:
        h=hashlib.sha256(wp.read_bytes()).hexdigest()
        c=call('check-workspace',wp,'--expect-workspace',h);assert c.returncode==0 and not c.stderr,(wp,c.stderr)
        pin=json.loads(c.stdout)['plan_hash'];pins.add(pin)
        run=call('run-workspace',wp,'--expect-plan',pin,'--expect-workspace',h)
        assert run.returncode==0 and not run.stderr and json.loads(run.stdout)==want,(wp,run.stdout,run.stderr)
        for stale in (call('run-workspace',wp,'--expect-plan','0'*64,'--expect-workspace',h),call('run-workspace',wp,'--expect-plan',pin,'--expect-workspace','0'*64)):
            assert stale.returncode!=0 and not stale.stdout
        assert hashlib.sha256(wp.read_bytes()).hexdigest()==h
    assert len(pins)==1
print(f'PASS {len(cases)} exact, {len(bad)} whole refusals both DSL, {len(saved)} byte-pinned workspaces and stale-pin refusals')
