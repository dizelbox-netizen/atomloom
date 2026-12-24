"""Independent exact checks through authored and portable DSLs; trusted CLI only."""
import copy,hashlib,json,random,subprocess,sys,tempfile
from pathlib import Path
sys.dont_write_bytecode=True
from oracle import oracle
if not __debug__ or len(sys.argv)!=3:raise SystemExit("usage: python -B check.py CLI EXPECTED_CLI_SHA256")
cli=Path(sys.argv[1]).resolve(strict=True);assert hashlib.sha256(cli.read_bytes()).hexdigest()==sys.argv[2]
here=Path(__file__).resolve().parent;base=json.loads((here/'input.json').read_text())
assert oracle(base)==json.loads((here/'expected.json').read_text())
workspace=here/'workspace.json';assert json.loads(workspace.read_text())==dict(format='atomloom.studio.workspace',version=1,formula=(here/'flow.loom').read_text(),inputs=(here/'input.json').read_text())
M=2**63-1;L=-2**63
def put(**kw):return dict(copy.deepcopy(base),**kw)
def arc(a,b,c,w):return dict(**{'from':a,'to':b,'capacity':c,'unit_cost':w})
def commodity(a,b,d):return dict(source=a,target=b,demand=d)
def interval(r,s,e,c):return dict(resource=r,start=s,end=e,cost=c)
def edge(a,b):return dict(left=a,right=b)
def candidate(a,b,c):return dict(left=a,right=b,cost=c)
cases=[base,
    put(commodity_node_count=1,commodity_arcs=[],commodity_commodities=[],intervals_resource_count=0,intervals_requests=[],augment_node_count=1,augment_base_edges=[],augment_candidate_edges=[],tree_parents=[-1],tree_demands=[0],tree_cut_costs=[0],tree_capacity=0),
    put(commodity_node_count=2,commodity_arcs=[arc(0,1,M,M)],commodity_commodities=[commodity(0,1,M)],intervals_resource_count=1,intervals_requests=[[interval(0,L,-1,L)],[interval(0,-1,M,M)]],augment_node_count=3,augment_base_edges=[edge(0,1)],augment_candidate_edges=[candidate(1,2,M),candidate(2,0,M)],tree_parents=[-1,0,1],tree_demands=[M,M,M],tree_cut_costs=[0,M,M],tree_capacity=M),
    put(commodity_node_count=3,commodity_arcs=[arc(0,1,2,1),arc(1,2,2,1)],commodity_commodities=[commodity(0,2,2),commodity(0,2,2)],intervals_resource_count=1,intervals_requests=[[interval(0,0,2,0)],[interval(0,1,3,0)]],augment_node_count=2,augment_base_edges=[edge(0,1)],augment_candidate_edges=[],tree_parents=[-1],tree_demands=[2],tree_cut_costs=[0],tree_capacity=1),
    put(commodity_node_count=3,commodity_arcs=[arc(0,1,2,0),arc(1,2,2,0),arc(0,2,2,0)],commodity_commodities=[commodity(0,2,1)],intervals_resource_count=2,intervals_requests=[[interval(0,0,2,0),interval(1,0,2,0)],[interval(0,2,3,0),interval(1,2,3,0)]],augment_node_count=4,augment_base_edges=[edge(0,1),edge(1,2),edge(2,0)],augment_candidate_edges=[candidate(1,3,0),candidate(3,2,0),candidate(0,3,0)],tree_parents=[-1,2,0],tree_demands=[0,1,2],tree_cut_costs=[0,0,0],tree_capacity=2),
    put(commodity_arcs=list(reversed(base['commodity_arcs'])),intervals_requests=[[]],augment_candidate_edges=list(reversed(base['augment_candidate_edges'])),tree_demands=[0]*6,tree_cut_costs=[0]*6,tree_capacity=0)]
r=random.Random(48)
for _ in range(18):
    n=r.randrange(2,6);arcs=[arc(i,j,r.randrange(0,6),r.randrange(0,8)) for i in range(n) for j in range(n) if i!=j and r.randrange(3)==0];r.shuffle(arcs)
    commodities=[commodity(a,b,r.randrange(1,5)) for a,b in (r.sample(range(n),2) for _ in range(r.randrange(0,4)))]
    rc=r.randrange(1,4);requests=[]
    for _ in range(r.randrange(0,6)):
        slots=[]
        for _ in range(r.randrange(0,5)):
            start=r.randrange(-5,8);slots.append(interval(r.randrange(rc),start,start+r.randrange(1,5),r.randrange(-5,8)))
        requests.append(slots)
    g=r.randrange(1,6);pairs=[(i,j) for i in range(g) for j in range(i+1,g)];r.shuffle(pairs)
    cut=r.randrange(len(pairs)+1);base_edges=[edge(i,j) for i,j in pairs[:cut]];cand=[candidate(i,j,r.randrange(0,9)) for i,j in pairs[cut:] if r.randrange(2)]
    t=r.randrange(1,7);parents=[-1]+[r.randrange(i) for i in range(1,t)]
    cases.append(put(commodity_node_count=n,commodity_arcs=arcs,commodity_commodities=commodities,intervals_resource_count=rc,intervals_requests=requests,
      augment_node_count=g,augment_base_edges=base_edges,augment_candidate_edges=cand,tree_parents=parents,tree_demands=[r.randrange(0,5) for _ in range(t)],tree_cut_costs=[0]+[r.randrange(0,8) for _ in range(t-1)],tree_capacity=r.randrange(0,8)))
bad=[
    put(commodity_node_count=0),put(commodity_node_count=6),put(commodity_arcs=base['commodity_arcs']+[base['commodity_arcs'][0]]),
    put(commodity_arcs=[arc(0,0,1,1)]),put(commodity_arcs=[arc(0,1,-1,1)]),put(commodity_arcs=[arc(0,1,1,-1)]),
    put(commodity_arcs=[dict(arc(0,1,1,1),extra=0)]),put(commodity_commodities=[commodity(0,0,1)]),put(commodity_commodities=[commodity(0,4,0)]),put(commodity_commodities=[commodity(0,4,1)]*5),
    put(intervals_resource_count=-1),put(intervals_resource_count=13),put(intervals_requests=[[]]*8),put(intervals_requests=[[interval(0,0,1,1)]*7]),
    put(intervals_requests=[[interval(0,1,1,0)]]),put(intervals_requests=[[interval(2,0,1,0)]]),put(intervals_requests=[[dict(interval(0,0,1,0),extra=0)]]),put(intervals_requests=[[interval(0,0,1,True)]]),
    put(augment_node_count=0),put(augment_node_count=13),put(augment_candidate_edges=[candidate(0,1,1)]*16),
    put(augment_base_edges=[edge(0,1),edge(1,0)]),put(augment_candidate_edges=[candidate(0,1,0)]),put(augment_candidate_edges=[candidate(2,2,0)]),put(augment_candidate_edges=[candidate(0,3,-1)]),
    put(tree_parents=[],tree_demands=[],tree_cut_costs=[]),put(tree_parents=[-1]+[0]*17,tree_demands=[0]*18,tree_cut_costs=[0]*18),
    put(tree_capacity=-1),put(tree_parents=[-1,2,1],tree_demands=[0]*3,tree_cut_costs=[0]*3),put(tree_parents=[0,0],tree_demands=[0,0],tree_cut_costs=[0,0]),
    put(tree_parents=[-1,2],tree_demands=[0,0],tree_cut_costs=[0,0]),put(tree_parents=[-1,0],tree_demands=[1,-1],tree_cut_costs=[0,1]),put(tree_parents=[-1,0],tree_demands=[0,0],tree_cut_costs=[1,0])]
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
    h=hashlib.sha256(workspace.read_bytes()).hexdigest()
    c=call('check-workspace',workspace,'--expect-workspace',h);assert c.returncode==0 and not c.stderr
    plan=json.loads(c.stdout)['plan_hash']
    result=call('run-workspace',workspace,'--expect-plan',plan,'--expect-workspace',h)
    assert result.returncode==0 and not result.stderr and json.loads(result.stdout)==oracle(base)
    for stale in (call('run-workspace',workspace,'--expect-plan','0'*64,'--expect-workspace',h),call('run-workspace',workspace,'--expect-plan',plan,'--expect-workspace','0'*64)):
        assert stale.returncode!=0 and not stale.stdout
    assert hashlib.sha256(workspace.read_bytes()).hexdigest()==h
print(f'PASS {len(cases)} exact, {len(bad)} whole refusals both DSL, semantic compile and byte-pinned Workspace with stale-pin refusals')
