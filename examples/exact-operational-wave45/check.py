import json,random,sys,subprocess,tempfile
from pathlib import Path
sys.dont_write_bytecode=True
from oracle import ref
if not __debug__ or len(sys.argv)!=2:raise SystemExit("usage: python -B check.py /path/to/atomloom")
c=Path(sys.argv[1]).resolve(strict=True);here=Path(__file__).resolve().parent
base=json.loads((here/'input.json').read_text());assert ref(base)==json.loads((here/'expected.json').read_text())
hi=(1<<63)-1;lo=-(1<<63)
cases=[base,dict(base,band_node_count=0,band_edges=[],packing_sets=[],packing_weights=[],robust_scenarios=[[]],disp_distances=[],disp_count=0,degree_degrees=[],degree_edges=[],machines_jobs=[]),
dict(base,packing_sets=[[0],[63]],packing_weights=[hi,hi],robust_scenarios=[[[lo,hi],[hi,lo]]],disp_distances=[[0,hi,hi],[hi,0,hi],[hi,hi,0]],disp_count=3,degree_degrees=[2,2,2],degree_edges=[dict(left=0,right=1,weight=hi),dict(left=1,right=2,weight=hi)],machines_jobs=[dict(duration_a=hi,duration_b=hi,weight=hi)]*3),
dict(base,band_edges=[],packing_sets=[[0],[1]],packing_weights=[0,-1],robust_scenarios=[[[0,0],[0,0]]],disp_distances=[[0,0],[0,0]],disp_count=1,degree_degrees=[1,1],degree_edges=[dict(left=0,right=1,weight=0)],machines_jobs=[dict(duration_a=1,duration_b=1,weight=0)]*3)]
r=random.Random(1868)
for _ in range(20):
 n=r.randrange(1,6)
 edges=[dict(left=i,right=j) for i in range(n) for j in range(i+1,n) if r.random()<.6]
 d=[[0]*n for _ in range(n)]
 for i in range(n):
  for j in range(i+1,n):d[i][j]=d[j][i]=r.randrange(20)
 cases.append(dict(base,band_node_count=n,band_edges=edges,packing_sets=[r.sample(range(8),r.randrange(1,4)) for _ in range(n)],packing_weights=[r.randrange(-5,10) for _ in range(n)],robust_scenarios=[[[r.randrange(-8,9) for _ in range(n)] for _ in range(n)] for _ in range(3)],disp_distances=d,disp_count=r.randrange(n+1),degree_degrees=[r.randrange(n) for _ in range(n)],degree_edges=[dict(z,weight=r.randrange(-5,10)) for z in edges],machines_jobs=[dict(duration_a=r.randrange(1,6),duration_b=r.randrange(1,6),weight=r.randrange(6)) for _ in range(n)]))
bad=[dict(base,band_node_count=9),dict(base,band_edges=[dict(left=0,right=0)]),dict(base,band_edges=[dict(left=0,right=1),dict(left=1,right=0)]),dict(base,packing_sets=[[0,0]],packing_weights=[2]),dict(base,packing_sets=[[64]],packing_weights=[1]),dict(base,packing_sets=[[]],packing_weights=[1]),dict(base,packing_weights=[1]),dict(base,robust_scenarios=[]),dict(base,robust_scenarios=[[[1,2],[3]]]),dict(base,robust_scenarios=[[[True]]]),dict(base,disp_count=4),dict(base,disp_distances=[[0,1],[2,0]],disp_count=1),dict(base,disp_distances=[[1]],disp_count=1),dict(base,degree_edges=[dict(left=0,right=1,weight=True)]),dict(base,degree_degrees=[4,1,1,1]),dict(base,machines_jobs=[dict(duration_a=0,duration_b=1,weight=1)]),dict(base,machines_jobs=[dict(duration_a=1,duration_b=1,weight=-1)]),dict(base,machines_jobs=[dict(duration_a=1,duration_b=1,weight=1)]*8)]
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
