"""Verify whole formula in authored and portable forms; no live operations."""
import json,random,sys
from pathlib import Path
import subprocess,tempfile
sys.dont_write_bytecode=True
from oracle import ref
if not __debug__ or len(sys.argv)!=2:raise SystemExit("usage: python3 -B check.py /absolute/path/to/atomloom")
c=Path(sys.argv[1]).resolve(strict=True);here=Path(__file__).resolve().parent
base=json.loads((here/'input.json').read_text())
assert ref(base)==json.loads((here/'expected.json').read_text())
lo,hi=-(1<<63),(1<<63)-1
cases=[base,
 dict(base,feedback_node_count=0,feedback_arcs=[],intervals_intervals=[],super_strings=[[],[]],setup_jobs=[],setup_initial_setup=[],setup_setup=[],labels_unary=[],labels_edges=[],path_costs=[[None]],path_start=0,path_end=0),
 dict(base,feedback_node_count=3,feedback_arcs=[{'from':0,'to':1,'weight':hi},{'from':1,'to':0,'weight':hi},{'from':1,'to':2,'weight':hi},{'from':2,'to':1,'weight':hi}],intervals_intervals=[{'start':lo,'end':hi,'weight':hi},{'start':lo,'end':0,'weight':hi},{'start':0,'end':hi,'weight':hi}],intervals_capacity=2,super_strings=[[lo,hi],[hi,lo]],setup_jobs=[{'duration':hi,'weight':hi},{'duration':hi,'weight':hi}],setup_initial_setup=[hi,hi],setup_setup=[[0,hi],[hi,0]],labels_unary=[[lo,hi],[hi,lo]],labels_edges=[{'left':0,'right':1,'weight':hi}],path_costs=[[None,lo,None],[None,None,lo],[None,None,None]],path_start=0,path_end=2),
 dict(base,feedback_node_count=3,feedback_arcs=[],intervals_intervals=[{'start':0,'end':1,'weight':0},{'start':1,'end':2,'weight':0},{'start':-1,'end':2,'weight':-10}],intervals_capacity=1,super_strings=[[1],[1],[]],setup_jobs=[{'duration':1,'weight':0},{'duration':1,'weight':0}],setup_initial_setup=[2,1],setup_setup=[[0,1],[5,0]],labels_unary=[[None,None]],labels_edges=[],path_costs=[[None,None],[None,None]],path_start=0,path_end=1)]
rng=random.Random(1838)
for z in range(16):
 n=rng.randrange(2,6);arcs=[dict({'from':i},to=j,weight=rng.randrange(6)) for i in range(n) for j in range(n) if i!=j and rng.random()<.4]
 intervals=[]
 for i in range(6):
  a=rng.randrange(-3,5);intervals.append(dict(start=a,end=a+rng.randrange(1,5),weight=rng.randrange(-4,10)))
 words=[[rng.randrange(2) for _ in range(rng.randrange(1,4))] for _ in range(3)]
 jobs=[dict(duration=rng.randrange(1,6),weight=rng.randrange(6)) for _ in range(n)]
 setup=[[rng.randrange(5) for _ in range(n)] for _ in range(n)];initial=[rng.randrange(5) for _ in range(n)]
 unary=[[None if rng.random()<.15 else rng.randrange(-4,6) for _ in range(3)] for _ in range(n)]
 edges=[dict(left=i,right=j,weight=rng.randrange(6)) for i in range(n) for j in range(i+1,n) if rng.random()<.5]
 costs=[[None if i==j or rng.random()<.3 else rng.randrange(-5,7) for j in range(n)] for i in range(n)]
 cases.append(dict(base,feedback_node_count=n,feedback_arcs=arcs,intervals_intervals=intervals,intervals_capacity=rng.randrange(1,4),super_strings=words,setup_jobs=jobs,setup_initial_setup=initial,setup_setup=setup,labels_unary=unary,labels_edges=edges,path_costs=costs,path_start=n-1,path_end=0))
bad=[
 dict(base,feedback_node_count=-1),dict(base,feedback_arcs=[{'from':0,'to':0,'weight':1}]),
 dict(base,intervals_capacity=0),dict(base,intervals_intervals=[{'start':3,'end':3,'weight':1}]),
 dict(base,super_strings=[[True]]),dict(base,super_strings=[[0]*9]),
 dict(base,setup_initial_setup=[1]),dict(base,setup_jobs=[{'duration':0,'weight':1}],setup_initial_setup=[0],setup_setup=[[0]]),
 dict(base,labels_unary=[[0,1],[0]],labels_edges=[]),dict(base,labels_edges=[{'left':0,'right':0,'weight':1}]),
 dict(base,path_start=3,path_end=3),dict(base,path_costs=[[None,1],[None]],path_start=0,path_end=1)]
with tempfile.TemporaryDirectory() as path:
 p=Path(path)/'input.json';src=here/'flow.loom';portable=here/'flow.loom.json'
 def invoke(cmd,formula):
  return subprocess.run([c,cmd,formula,'--input',p],capture_output=True,stdin=subprocess.DEVNULL,timeout=30)
 for x in cases:
  p.write_text(json.dumps(x));a,b=invoke('run-text',src),invoke('run',portable)
  assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr,(x,a.stderr,b.stderr)
  want=ref(x);assert a.stdout==b.stdout and json.loads(a.stdout)==want,(x,a.stdout,want)
 for x in bad:
  p.write_text(json.dumps(x));a,b=invoke('run-text',src),invoke('run',portable)
  assert a.returncode==b.returncode==1 and not a.stdout and not b.stdout,(x,a.returncode,b.returncode,a.stdout,b.stdout)
print(f'PASS {len(cases)} exact and {len(bad)} whole refusals both DSL')
