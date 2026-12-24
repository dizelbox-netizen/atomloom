"""Independent brute-word oracles for saved, synthetic finite event contracts."""
import copy
import itertools
import json
import random
import subprocess
import sys
import tempfile
from pathlib import Path

ids=["compile","compare","completion","counts","finite","rank","unrank","prefix_free","sync"]
ops=["logic."+s for s in (
 "determinize_epsilon_nfa","compare_dfa_languages","shortest_dfa_completion","count_dfa_words_by_length",
 "analyze_dfa_language_finiteness","rank_dfa_accepted_word","unrank_dfa_accepted_word","audit_dfa_prefix_free",
 "shortest_dfa_synchronizing_word")]
ports=[
 dict(state_count="int64",alphabet_size="int64",start="int64",accepting="array",edges="records"),
 dict(left="object",right="object"),dict(dfa="object",prefix="array"),dict(dfa="object",max_length="int64"),
 dict(dfa="object"),dict(dfa="object",word="array"),dict(dfa="object",length="int64",rank="string"),
 dict(dfa="object"),dict(dfa="object",states="array")]
def machine(rows,accept,start=0):
 return dict(transitions=rows,accepting=accept,start=start)
def alphabet(d):return range(len(d["transitions"][0]))
def words(d,maxlen):
 for n in range(maxlen+1):yield from itertools.product(alphabet(d),repeat=n)
def at(d,w,q=None):
 if q is None:q=d["start"]
 for s in w:q=d["transitions"][q][s]
 return q
def accepted(d,w,q=None):return d["accepting"][at(d,w,q)]
def first(xs):return next(iter(xs),None)
def lst(w):return None if w is None else list(w)
def determinize(state_count,alphabet_size,start,accepting,edges):
 # Direct set saturation; each discovered subset is named by its first
 # shortest/lexicographic input word. No bitset implementation shared with Go.
 def close(initial):
  out=set(initial)
  while True:
   found=out|{e["to"] for e in edges if e["symbol"]==-1 and e["from"] in out}
   if found==out:return frozenset(out)
   out=found
 def move(q,s):return close({e["to"] for e in edges if e["symbol"]==s and e["from"] in q})
 sets=[close({start})];rows=[]
 for q in sets:
  row=[]
  for s in range(alphabet_size):
   nxt=move(q,s)
   if nxt not in sets:sets.append(nxt)
   row.append(sets.index(nxt))
  rows.append(row)
 return machine(rows,[bool(set(accepting)&q) for q in sets])
def compare(left,right):
 # A shortest witness cannot repeat a pair of states, hence length < n*m.
 bound=len(left["transitions"])*len(right["transitions"])-1
 # Exhaust word enumeration for small test machines; don't invoke this oracle
 # with large-product machines (the production algorithm is bounded BFS).
 l=first(w for w in words(left,bound) if accepted(left,w) and not accepted(right,w))
 r=first(w for w in words(right,bound) if accepted(right,w) and not accepted(left,w))
 return dict(equivalent=l is None and r is None,left_subset_of_right=l is None,
             right_subset_of_left=r is None,left_only=lst(l),right_only=lst(r))
def completion(dfa,prefix):
 q=at(dfa,prefix);s=first(w for w in words(dfa,len(dfa["transitions"])-1) if accepted(dfa,w,q))
 return dict(prefix_state=q,prefix_accepted=dfa["accepting"][q],extendable=s is not None,
             suffix=lst(s),accepting_state=None if s is None else at(dfa,s,q))
def counts(dfa,max_length):
 assert max_length<=12
 vals=[sum(accepted(dfa,w) for w in itertools.product(alphabet(dfa),repeat=n)) for n in range(max_length+1)]
 return dict(length_counts=[dict(length=n,count=str(c)) for n,c in enumerate(vals)],total_count=str(sum(vals)))
def finite(dfa):
 n=len(dfa["transitions"])
 # Word-length proof independent of Go graph scan: after removing repeated
 # states from any accepted word of length >=2n, one can repeatedly shorten by
 # at most n until an accepted word has length n..2n-1. Such a word exists
 # exactly iff the language is infinite, because any length >=n pumps.
 accepted_words=[w for w in words(dfa,2*n-1) if accepted(dfa,w)]
 infinite=any(len(w)>=n for w in accepted_words)
 if not infinite:return dict(finite=True,count=str(len(accepted_words)),maximum_length=max(map(len,accepted_words),default=None),pumping=None)
 # Check deterministic certificate tie policy separately with brute words.
 for q in range(n):
  p=first(w for w in words(dfa,n-1) if at(dfa,w)==q)
  z=first(w for w in words(dfa,n-1) if accepted(dfa,w,q))
  if p is None or z is None:continue
  for s in alphabet(dfa):
   t=at(dfa,[s],q)
   c=first(w for w in words(dfa,n-1) if at(dfa,w,t)==q)
   if c is not None:
    loop=(s,)+c
    assert loop and all(accepted(dfa,p+loop*j+z) for j in range(4))
    return dict(finite=False,count=None,maximum_length=None,pumping=dict(state=q,prefix=lst(p),loop=lst(loop),suffix=lst(z)))
 raise AssertionError("missing pumping certificate")
def accepted_length(d,n):
 assert n<=12
 return [w for w in itertools.product(alphabet(d),repeat=n) if accepted(d,w)]
def rank(dfa,word):
 a=accepted_length(dfa,len(word));w=tuple(word)
 return dict(accepted=w in a,rank=str(a.index(w)) if w in a else None,length_count=str(len(a)))
def unrank(dfa,length,rank):
 a=accepted_length(dfa,length);i=int(rank)
 return dict(exists=i<len(a),word=lst(a[i]) if i<len(a) else None,length_count=str(len(a)))
def prefix_free(dfa):
 n=len(dfa["transitions"])
 for p in words(dfa,n-1):
  if not accepted(dfa,p):continue
  z=first(w for w in words(dfa,n) if w and accepted(dfa,p+w))
  if z is not None:return dict(prefix_free=False,shorter=lst(p),longer=lst(p+z))
 return dict(prefix_free=True,shorter=None,longer=None)
def sync(dfa,states):
 # For small sets a shortest synchronizer has no repeated nonempty subsets.
 n=len(dfa["transitions"])
 for w in words(dfa,2**n-2):
  ends={at(dfa,w,q) for q in states}
  if len(ends)==1:return dict(synchronizable=True,word=lst(w),state=next(iter(ends)))
 return dict(synchronizable=False,word=None,state=None)
oracles=[determinize,compare,completion,counts,finite,rank,unrank,prefix_free,sync]
nfa=dict(state_count=3,alphabet_size=2,start=0,accepting=[2],edges=[dict(from_=0,to=1,symbol=-1),dict(from_=1,to=1,symbol=0),dict(from_=1,to=2,symbol=1)])
for e in nfa["edges"]:e["from"]=e.pop("from_")
# Protocol v1: exactly one request token (0), then finish (1).
# Protocol v2: any number of request tokens then finish; explicit acceptance
# language, not a claim about real HTTP, identity, access, or policy.
old=machine([[1,2],[2,3],[2,2],[2,2]],[False,False,False,True])
compiled=determinize(**nfa)
sample=[nfa,dict(left=compiled,right=old),dict(dfa=compiled,prefix=[0,0]),
 dict(dfa=compiled,max_length=6),dict(dfa=compiled),dict(dfa=compiled,word=[0,0,1]),
 dict(dfa=compiled,length=3,rank="0"),dict(dfa=compiled),dict(dfa=compiled,states=[0,1,2,3])]
def strict(got,want):
 assert type(got) is type(want),(got,want)
 if isinstance(want,dict):
  assert got.keys()==want.keys(),(got,want)
  for k in want:strict(got[k],want[k])
 elif isinstance(want,list):
  assert len(got)==len(want)
  for a,b in zip(got,want):strict(a,b)
 else:assert got==want,(got,want)
def bundle():
 inputs={};data={};steps=[];lines=[];outs={}
 for i,(ident,op,ps,s) in enumerate(zip(ids,ops,ports,sample)):
  bindings={}
  for k,typ in ps.items():
   if i and k in ("dfa","left"):bindings[k]="steps.compile";continue
   name=(k if i==0 else ident+"_"+k)
   inputs[name]=typ;data[name]=s[k];bindings[k]="inputs."+name
  use=op+"@1.0.0"
  steps.append(dict(id=ident,use=use,with_={k:dict(ref=v) for k,v in bindings.items()}))
  steps[-1]["with"]=steps[-1].pop("with_")
  lines.append("let "+ident+" = "+use+"("+", ".join(k+" = $"+v for k,v in bindings.items())+");")
  outs[ident]=dict(ref="steps."+ident)
 text="loom 1;\nformula finite_protocol53;\n"+"".join(f"input {k}: {v};\n" for k,v in inputs.items())+"\n".join(lines)+"\n"+"".join(f"output {k} = $steps.{k};\n" for k in outs)
 return dict(schema=1,name="finite_protocol53",inputs=inputs,steps=steps,outputs=outs),text,data,{i:o(**s) for i,o,s in zip(ids,oracles,sample)}
def main():
 cli=Path(sys.argv[1]).resolve(strict=True);rng=random.Random(5312011);count=refused=0
 with tempfile.TemporaryDirectory() as td:
  p=Path(td);j=p/"f.json";t=p/"f.loom";q=p/"input.json"
  def run(i,inp,reject=False,expected=None):
   nonlocal count,refused
   op=ops[i]+"@1.0.0";ps=ports[i]
   j.write_text(json.dumps(dict(schema=1,name="probe",inputs=ps,steps=[dict(id="r",use=op,**{"with":{k:dict(ref="inputs."+k) for k in ps}})],outputs=dict(report=dict(ref="steps.r")))))
   t.write_text("loom 1;\nformula probe;\n"+"".join(f"input {k}: {v};\n" for k,v in ps.items())+"let r = "+op+"("+",".join(k+"=$inputs."+k for k in ps)+");\noutput report=$steps.r;\n")
   q.write_text(json.dumps(inp))
   rs=[subprocess.run([cli,cmd,f,"--input",q],capture_output=True,timeout=30,stdin=subprocess.DEVNULL) for cmd,f in (("run",j),("run-text",t))]
   if reject:
    assert all(r.returncode==1 and not r.stdout.strip() for r in rs),(i,inp,[(r.returncode,r.stderr,r.stdout) for r in rs])
    refused+=1;return
   assert all(r.returncode==0 and not r.stderr for r in rs),(i,inp,[r.stderr for r in rs]);assert rs[0].stdout==rs[1].stdout
   got=json.loads(rs[0].stdout)["report"];strict(got,oracles[i](**inp) if expected is None else expected);count+=1
   return got
  for i,s in enumerate(sample):run(i,s)
  for trial in range(16):
   n=rng.randrange(1,4);k=rng.randrange(0,3)
   def rd():return machine([[rng.randrange(n) for _ in range(k)] for j in range(n)],[rng.choice([True,False]) for _ in range(n)],rng.randrange(n))
   d=rd();e=rd();w=[rng.randrange(k) for _ in range(4)] if k else []
   # All brute witness bounds at n<=3.
   for i,s in enumerate((dict(left=d,right=e),dict(dfa=d,prefix=w),dict(dfa=d,max_length=5),
                         dict(dfa=d),dict(dfa=d,word=w),dict(dfa=d,length=len(w),rank=str(trial%3)),
                         dict(dfa=d),dict(dfa=d,states=list(range(n)))),1):run(i,s)
   edges=[{"from":f,"to":t,"symbol":s} for f,t,s in itertools.product(range(n),range(n),range(-1,k)) if rng.randrange(3)==0]
   inp=dict(state_count=n,alphabet_size=k,start=rng.randrange(n),accepting=[i for i in range(n) if rng.randrange(2)],edges=edges)
   d=run(0,inp)
   if trial%4==0:strict(run(0,dict(inp,edges=edges[::-1])),d)
  # Exact large counts/ranking from closed form, independently of the word enumerator.
  full=machine([[0]*8],[True]);n=256;total=8**n
  run(3,dict(dfa=full,max_length=n),expected=dict(length_counts=[dict(length=i,count=str(8**i)) for i in range(n+1)],total_count=str((8**(n+1)-1)//7)))
  run(5,dict(dfa=full,word=[7]*n),expected=dict(accepted=True,rank=str(total-1),length_count=str(total)))
  run(6,dict(dfa=full,length=n,rank=str(total-1)),expected=dict(exists=True,word=[7]*n,length_count=str(total)))
  run(6,dict(dfa=full,length=n,rank=str(total)),expected=dict(exists=False,word=None,length_count=str(total)))
  bad=[
   (0,dict(nfa,state_count=17)),(0,dict(nfa,alphabet_size=9)),(0,dict(nfa,accepting=[2,2])),
   (0,dict(nfa,edges=nfa["edges"]+[nfa["edges"][0]])),(0,dict(nfa,edges=[{"from":0,"to":1,"symbol":-2}])),
   (0,dict(nfa,edges=[{"from":0,"to":3,"symbol":0}])),(0,dict(nfa,edges=[{"from":0,"to":1,"symbol":0,"extra":1}])),
   (1,dict(left=compiled,right=machine([[0]],[True]))),(1,dict(left=dict(compiled,extra=0),right=old)),
   (2,dict(dfa=compiled,prefix=[True])),(2,dict(dfa=compiled,prefix=[0]*257)),(2,dict(dfa=compiled,prefix=[2])),
   (3,dict(dfa=compiled,max_length=257)),(3,dict(dfa=compiled,max_length=-1)),(3,dict(dfa=machine([[]]*65,[False]*65),max_length=0)),
   (4,dict(dfa=machine([[0]*9],[True]))),(4,dict(dfa=machine([[1],[0,1]],[True,False]))),
   (4,dict(dfa=machine([[0]],[1]))),(5,dict(dfa=compiled,word=[-1])),
   (6,dict(dfa=compiled,length=2,rank="00")),(6,dict(dfa=compiled,length=2,rank="-1")),(6,dict(dfa=compiled,length=2,rank="1e1")),
   (7,dict(dfa=machine([[1]],[True]))),(8,dict(dfa=compiled,states=[])),(8,dict(dfa=compiled,states=[0,0])),
   (8,dict(dfa=machine([[]]*17,[False]*17),states=[0])),
  ]
  # nth symbol from end NFA, reachable subset states exceed 64 (no silent truncation).
  edges=[dict({"from":0,"to":0},symbol=s) for s in range(2)]+[{"from":0,"to":1,"symbol":1}]
  edges += [{"from":i,"to":i+1,"symbol":s} for i in range(1,7) for s in range(2)]
  bad.append((0,dict(state_count=8,alphabet_size=2,start=0,accepting=[7],edges=edges)))
  for i,s in bad:run(i,s,True)
  here=Path(__file__).parent;portable,text,data,expected=bundle()
  strict(json.loads((here/"formula.json").read_text()),portable);assert (here/"formula.loom").read_text()==text
  strict(json.loads((here/"input.json").read_text()),data);strict(json.loads((here/"expected.json").read_text()),expected)
  rs=[subprocess.run([cli,cmd,here/f,"--input",here/"input.json"],capture_output=True,timeout=30,stdin=subprocess.DEVNULL) for cmd,f in (("run","formula.json"),("run-text","formula.loom"))]
  assert all(r.returncode==0 and not r.stderr for r in rs) and rs[0].stdout==rs[1].stdout;strict(json.loads(rs[0].stdout),expected)
 print(f"{count} positive oracle cases, {refused} whole refusals, both DSL; 9-atom finite protocol bundle")
if __name__=="__main__":main()
