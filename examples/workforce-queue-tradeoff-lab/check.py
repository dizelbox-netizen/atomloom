"""Offline independent roster enumeration, dual-DSL and Workspace checker."""
import copy,hashlib,json,random,subprocess,sys,tempfile
from pathlib import Path
sys.dont_write_bytecode=True
from oracle import oracle
if not __debug__ or len(sys.argv)!=3:raise SystemExit("usage: python -B check.py CLI EXPECTED_CLI_SHA256")
cli=Path(sys.argv[1]).resolve(strict=True);assert hashlib.sha256(cli.read_bytes()).hexdigest()==sys.argv[2]
here=Path(__file__).resolve().parent
base=json.loads((here/'input.json').read_text());cases=[];saved=[]
for suffix in ('','-tight','-abstain','-stress-blocked','-signed'):
    ip=here/f'input{suffix}.json';ep=here/f'expected{suffix}.json';wp=here/f'workspace{suffix}.json'
    x=json.loads(ip.read_text());y=json.loads(ep.read_text())
    assert oracle(x)==y
    assert json.loads(wp.read_text())==dict(format='atomloom.studio.workspace',version=1,formula=(here/'flow.loom').read_text(),inputs=ip.read_text())
    cases.append(x);saved.append((wp,y))
assert [r['id'] for r in oracle(cases[0])['shortlist']]==['flexible','steady']
assert [r['id'] for r in oracle(cases[1])['shortlist']]==['steady']
assert not oracle(cases[2])['shortlist'] and not oracle(cases[3])['robust_feasible']
assert all(r['worst_cost']<0 for r in oracle(cases[4])['robust_feasible'])
M=2**63-1;L=-2**63
def put(**kw):return dict(copy.deepcopy(base),**kw)
def option(id,worker_ids,fixed_cost,normal_costs,normal_max_shifts,stress_costs,stress_max_shifts):
    return dict(id=id,worker_ids=worker_ids,fixed_cost=fixed_cost,normal_costs=normal_costs,normal_max_shifts=normal_max_shifts,stress_costs=stress_costs,stress_max_shifts=stress_max_shifts)
def one(value,fee=0):return option('single',['A'],fee,[[value]],[1],[[value]],[1])
def one_input(op,**kw):return put(task_ids=['task'],scenarios=[op],**kw)
def change(**kw):return dict(copy.deepcopy(base['scenarios'][0]),**kw)
tie=copy.deepcopy(base['scenarios'][1]);tie['id']='steady-tie'
cases.extend([put(scenarios=list(reversed(base['scenarios']))),put(scenarios=base['scenarios']+[tie]),
    one_input(one(L),fixed_budget=0,worst_total_budget=0),one_input(one(M),fixed_budget=0,worst_total_budget=M),
    one_input(option('normal-high',['A'],0,[[9]],[1],[[-1]],[1]),fixed_budget=0,worst_total_budget=9),
    one_input(option('stress-only',['A'],0,[[None]],[1],[[1]],[1])),
    put(scenarios=[option('no-adjacent',['A'],0,[[0]]*4,[20],[[0]]*4,[20])])])
r=random.Random(1949)
for _ in range(15):
    n=r.randrange(1,6);ids=[f'task-{i}' for i in range(n)];r.shuffle(ids);opts=[]
    for j in range(r.randrange(1,6)):
        k=r.randrange(1,5);workers=[f'w{i}' for i in range(k)]
        def matrix():return [[None if r.randrange(5)==0 else r.randrange(-5,10) for _ in workers] for _ in ids]
        opts.append(option(f'option-{j}',workers,r.randrange(0,15),matrix(),[r.randrange(n+1) for _ in workers],matrix(),[r.randrange(n+1) for _ in workers]))
    r.shuffle(opts);cases.append(put(task_ids=ids,scenarios=opts,fixed_budget=r.randrange(0,20),worst_total_budget=r.randrange(0,50)))
bad=[put(task_ids=[]),put(task_ids=['x']*4),put(task_ids=['x','y','z',False]),put(task_ids=[str(i) for i in range(8)]),put(scenarios=[]),put(scenarios=base['scenarios']+[base['scenarios'][0]]),
     put(scenarios=[dict(base['scenarios'][0],id=str(i)) for i in range(9)]),put(fixed_budget=-1),put(worst_total_budget=-1),
     put(scenarios=[change(fixed_cost=-1)]),put(scenarios=[change(worker_ids=['A','A'])]),put(scenarios=[change(worker_ids=['A',True])]),put(scenarios=[change(worker_ids=['one'])]),
     put(scenarios=[change(normal_costs=[[0,1]])]),put(scenarios=[change(stress_costs=[[0,1,2]]*4)]),
     put(scenarios=[change(normal_max_shifts=[2])]),put(scenarios=[change(stress_max_shifts=[2,-1])]),
     put(scenarios=[change(normal_costs=[[True,1]]*4)]),put(scenarios=[change(stress_costs=[[0,1.5]]*4)]),
     put(scenarios=[option('overflow',['A','B'],0,[[M,M]]*4,[2,2],[[M,M]]*4,[2,2])]),
     one_input(one(M,1)),put(scenarios=[dict(base['scenarios'][0],id=42)]),
     put(scenarios=[option('too-many-workers',[str(i) for i in range(7)],0,[[1]*7]*4,[1]*7,[[1]*7]*4,[1]*7)])]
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
