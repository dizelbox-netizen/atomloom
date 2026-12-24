import json,random,sys,subprocess,tempfile
from pathlib import Path
sys.dont_write_bytecode=True
from oracle import ref
if not __debug__ or len(sys.argv)!=2:raise SystemExit("usage: python -B check.py /path/to/atomloom")
c=Path(sys.argv[1]).resolve(strict=True);here=Path(__file__).resolve().parent;base=json.loads((here/'input.json').read_text());assert ref(base)==json.loads((here/'expected.json').read_text())
hi=(1<<63)-1;lo=-(1<<63)
cases=[base,
 dict(base,roster_costs=[],roster_max_shifts=[],shop_jobs=[],routes_costs=[[0]],routes_demands=[],routes_vehicle_count=0,project_tasks=[],project_horizon=0,facility_costs=[],facility_demands=[],facility_capacities=[],facility_opening_costs=[],selection_projects=[]),
 dict(base,roster_costs=[[lo,None],[None,lo]],roster_max_shifts=[1,1],shop_jobs=[[dict(machine=0,duration=hi)]*2,[dict(machine=0,duration=hi)]],routes_costs=[[0,hi],[hi,0]],routes_demands=[hi],routes_capacity=hi,routes_vehicle_count=1,project_tasks=[dict(duration=1,demand=hi,predecessors=[])]*2,project_capacity=hi,facility_costs=[[hi],[hi]],facility_demands=[hi,0],facility_capacities=[hi],facility_opening_costs=[hi],selection_projects=[dict(cost=0,reward=hi,reliability_per_million=1000000,prerequisites=[])]*2),
 dict(base,roster_costs=[[None]],roster_max_shifts=[1],routes_vehicle_count=0,project_horizon=1,facility_capacities=[0,0],selection_budget=0)]
r=random.Random(1898)
for _ in range(18):
 n=r.randrange(1,5);d=[r.randrange(0,5) for _ in range(n)]
 cases.append(dict(base,roster_costs=[[None if r.random()<.2 else r.randrange(-3,8) for _ in range(3)] for _ in range(n)],roster_max_shifts=[r.randrange(4) for _ in range(3)],shop_jobs=[[dict(machine=r.randrange(2),duration=r.randrange(1,7)) for _ in range(2)] for _ in range(min(n,3))],routes_costs=[[0 if i==j else r.randrange(11) for j in range(n+1)] for i in range(n+1)],routes_demands=d,routes_capacity=r.randrange(1,7),routes_vehicle_count=r.randrange(1,4),project_tasks=[dict(duration=r.randrange(1,4),demand=r.randrange(4),predecessors=[j for j in range(i) if r.random()<.3]) for i in range(n)],project_capacity=r.randrange(1,5),project_horizon=6,facility_costs=[[None if r.random()<.2 else r.randrange(-3,8) for _ in range(3)] for _ in range(n)],facility_demands=d,facility_capacities=[r.randrange(6) for _ in range(3)],facility_opening_costs=[r.randrange(5) for _ in range(3)],selection_projects=[dict(cost=r.randrange(5),reward=r.randrange(-3,10),reliability_per_million=r.randrange(11)*100000,prerequisites=[j for j in range(i) if r.random()<.3]) for i in range(n)],selection_budget=r.randrange(8),selection_minimum_reliability_per_million=r.randrange(11)*100000))
bad=[dict(base,roster_costs=[[True,1]]),dict(base,roster_costs=[[1]]),dict(base,roster_max_shifts=[-1,2]),dict(base,shop_machine_count=0),dict(base,shop_jobs=[[dict(machine=2,duration=1)]]),dict(base,shop_jobs=[[dict(machine=0,duration=0)]]),dict(base,routes_vehicle_count=-1),dict(base,routes_demands=[-1,2,3]),dict(base,routes_costs=[[0,1],[1,0]]),dict(base,project_horizon=11),dict(base,project_tasks=[dict(duration=1,demand=1,predecessors=[0])]),dict(base,project_tasks=[dict(duration=0,demand=1,predecessors=[])]),dict(base,facility_opening_costs=[1,-1]),dict(base,facility_costs=[[1,1]]),dict(base,facility_demands=[-1,2,3]),dict(base,selection_minimum_reliability_per_million=1000001),dict(base,selection_projects=[dict(cost=1,reward=1,reliability_per_million=1000000,prerequisites=[1]),dict(cost=1,reward=1,reliability_per_million=1000000,prerequisites=[0])]),dict(base,selection_projects=[dict(cost=-1,reward=1,reliability_per_million=1,prerequisites=[])])]
with tempfile.TemporaryDirectory() as path:
 p=Path(path)/'input.json';src=here/'flow.loom';portable=here/'flow.loom.json'
 def invoke(cmd,formula):return subprocess.run([c,cmd,formula,'--input',p],capture_output=True,stdin=subprocess.DEVNULL,timeout=30)
 for x in cases:
  p.write_text(json.dumps(x));a,b=invoke('run-text',src),invoke('run',portable)
  assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr,(x,a.stderr,b.stderr)
  assert a.stdout==b.stdout and json.loads(a.stdout)==ref(x),(x,a.stdout,ref(x))
 for x in bad:
  p.write_text(json.dumps(x));a,b=invoke('run-text',src),invoke('run',portable)
  assert a.returncode==b.returncode==1 and not a.stdout and not b.stdout,(x,a.returncode,b.returncode,a.stdout,b.stdout)
print(f'PASS {len(cases)} exact and {len(bad)} whole refusals both DSL')
