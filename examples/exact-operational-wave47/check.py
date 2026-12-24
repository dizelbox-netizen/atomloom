import copy,hashlib,json,random,subprocess,sys,tempfile
from pathlib import Path
sys.dont_write_bytecode=True
from oracle import oracle
if not __debug__ or len(sys.argv)!=3:raise SystemExit("usage: python -B check.py CLI EXPECTED_CLI_SHA256")
cli=Path(sys.argv[1]).resolve(strict=True);assert hashlib.sha256(cli.read_bytes()).hexdigest()==sys.argv[2]
here=Path(__file__).resolve().parent
base=json.loads((here/"input.json").read_text());assert oracle(base)==json.loads((here/"expected.json").read_text())
M=2**63-1;L=-2**63
def replace(**kw):return dict(copy.deepcopy(base),**kw)
def edge(i,j,c):return dict(**{"from":i,"to":j,"cost":c})
def pair(i,j):return dict(left=i,right=j)
good=[base,replace(layout_flows=[],layout_distances=[],storage_demand=[],storage_prices=[],storage_capacity=0,storage_initial=0,storage_terminal=0,storage_max_change=0,batches_weights=[],batches_incompatibilities=[],cycles_node_count=0,cycles_edges=[]),
      replace(layout_flows=[[M,M],[M,M]],layout_distances=[[M,M],[M,M]],storage_demand=[M,M],storage_prices=[L,M],storage_capacity=2,storage_initial=0,storage_terminal=0,storage_max_change=2,batches_weights=[M,M],batches_capacity=M,batches_incompatibilities=[],cycles_node_count=2,cycles_edges=[edge(0,1,L),edge(1,0,L)]),
      replace(storage_demand=[0],storage_prices=[5],storage_capacity=2,storage_initial=2,storage_terminal=0,storage_max_change=2,batches_weights=[7],batches_capacity=6,batches_incompatibilities=[],cycles_node_count=3,cycles_edges=[edge(0,1,3),edge(1,2,4)]),
      replace(storage_demand=[],storage_prices=[],storage_capacity=2,storage_initial=1,storage_terminal=0,storage_max_change=2,cycles_node_count=3,cycles_edges=[edge(0,0,1),edge(1,2,0),edge(2,1,2)]),
      replace(cycles_node_count=3,cycles_edges=[edge(0,1,1),edge(1,0,0),edge(0,2,2),edge(2,0,-1)],layout_flows=[[0]*3 for _ in range(3)],layout_distances=[[9]*3 for _ in range(3)])]
rng=random.Random(47)
for _ in range(18):
    n=rng.randrange(0,6);m=rng.randrange(0,6);k=rng.randrange(0,4);h=rng.randrange(0,5);cap=rng.randrange(0,5)
    good.append(replace(layout_flows=[[rng.randrange(5) for _ in range(n)] for _ in range(n)],layout_distances=[[rng.randrange(5) for _ in range(n)] for _ in range(n)],
      storage_demand=[rng.randrange(5) for _ in range(h)],storage_prices=[rng.randrange(-4,8) for _ in range(h)],storage_capacity=cap,storage_initial=rng.randrange(cap+1),storage_terminal=rng.randrange(cap+1),storage_max_change=rng.randrange(5),
      batches_weights=[rng.randrange(1,8) for _ in range(m)],batches_capacity=rng.randrange(1,10),batches_incompatibilities=[pair(i,j) for i in range(m) for j in range(i+1,m) if rng.randrange(4)==0],
      cycles_node_count=k,cycles_edges=[edge(i,j,rng.randrange(-5,6)) for i in range(k) for j in range(k) if rng.randrange(3)==0]))
bad=[replace(layout_flows=[[True]],layout_distances=[[1]]),replace(layout_flows=[[1]],layout_distances=[]),replace(layout_flows=[[1]*9 for _ in range(9)],layout_distances=[[0]*9 for _ in range(9)]),replace(layout_flows=[[-1]],layout_distances=[[1]]),
     replace(storage_capacity=13),replace(storage_initial=-1),replace(storage_terminal=100),replace(storage_max_change=-1),replace(storage_demand=[-1,2]),replace(storage_prices=[1]),replace(storage_prices=[1.5,2]),
     replace(batches_weights=[0,1,2]),replace(batches_capacity=0),replace(batches_incompatibilities=[pair(0,1),pair(1,0)]),replace(batches_incompatibilities=[pair(0,0)]),replace(batches_incompatibilities=[dict(left=0,right=1,unexpected=1)]),replace(batches_weights=[1]*11,batches_incompatibilities=[]),
     replace(cycles_node_count=-1),replace(cycles_node_count=9),replace(cycles_edges=[edge(0,1,1),edge(0,1,2)]),replace(cycles_edges=[edge(0,1,False)]),replace(cycles_edges=[edge(-1,1,3)]),replace(cycles_edges=[dict(**{"from":0,"to":1,"cost":1,"extra":0})])]
def call(*args):return subprocess.run([str(cli),*map(str,args)],stdin=subprocess.DEVNULL,capture_output=True,timeout=40)
with tempfile.TemporaryDirectory() as path:
    p=Path(path)/"input.json"
    text=here/"flow.loom";portable=here/"flow.loom.json"
    c=call("compile-text",text);assert c.returncode==0 and not c.stderr and json.loads(c.stdout)==json.loads(portable.read_bytes()),(c.stdout,c.stderr)
    for x in good:
        p.write_text(json.dumps(x));a,b=call("run-text",text,"--input",p),call("run",portable,"--input",p)
        assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr,(x,a.stderr,b.stderr)
        assert a.stdout==b.stdout and json.loads(a.stdout)==oracle(x),(x,a.stdout,oracle(x))
    for x in bad:
        p.write_text(json.dumps(x));a,b=call("run-text",text,"--input",p),call("run",portable,"--input",p)
        assert a.returncode==b.returncode==1 and not a.stdout and not b.stdout,(x,a.returncode,b.returncode,a.stdout,b.stdout)
print(f"PASS {len(good)} exact and {len(bad)} whole refusals both DSL + semantic compile")
