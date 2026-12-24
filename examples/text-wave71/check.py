"""Independent Unicode string, grammar and edit-merge references."""
import itertools as it,json,random,subprocess,sys,tempfile
from functools import lru_cache
from pathlib import Path
OPS=["text.build_unicode_suffix_array","text.find_overlapping_multi_literal_spans","text.shortest_unique_starting_spans","text.minimum_palindromic_partition","text.find_bounded_levenshtein_spans","text.cyclic_burrows_wheeler_transform","text.inverse_cyclic_burrows_wheeler_transform","text.analyze_ll1_grammar","text.count_cnf_grammar_parses","text.merge_base_relative_rune_edits","text.find_pairwise_maximal_exact_spans"]
G=dict(terminals="array",nonterminals="array",start="string",productions="records")
PORTS=[dict(text="string"),dict(text="string",patterns="array"),dict(text="string"),dict(text="string"),dict(text="string",pattern="string",max_distance="int64"),dict(text="string"),dict(last="string",primary="int64"),G,dict(G,tokens="array"),dict(base="string",left="records",right="records"),dict(left="string",right="string",minimum_length="int64")]
def suffix(text):
 sa=sorted(range(len(text)),key=lambda i:text[i:]);lcp=[]
 for j,i in enumerate(sa):
  k=0
  if j:
   other=sa[j-1]
   while i+k<len(text) and other+k<len(text) and text[i+k]==text[other+k]:k+=1
  lcp.append(k)
 return dict(suffix_array=sa,lcp=lcp)
def multi(text,patterns):
 hits=[dict(start=i,end=i+len(p),pattern=j) for i in range(len(text)) for j,p in enumerate(patterns) if text.startswith(p,i)]
 return dict(matches=sorted(hits,key=lambda x:(x["start"],x["end"],x["pattern"])))
def unique(text):
 o=[]
 for i in range(len(text)):
  found=None
  for k in range(1,len(text)-i+1):
   p=text[i:i+k]
   if sum(text.startswith(p,j) for j in range(len(text)))==1:found=k;break
  o.append(found)
 return dict(lengths=o)
def palindrome(text):
 @lru_cache(None)
 def cuts(i):
  if i==len(text):return ()
  return min(((j,)+cuts(j) for j in range(i+1,len(text)+1) if text[i:j]==text[i:j][::-1]),key=lambda x:(len(x),x))
 c=cuts(0);return dict(part_count=len(c),end_offsets=list(c))
def distance(a,b):
 @lru_cache(None)
 def d(i,j):
  if i==len(a):return len(b)-j
  if j==len(b):return len(a)-i
  return min(1+d(i+1,j),1+d(i,j+1),(a[i]!=b[j])+d(i+1,j+1))
 return d(0,0)
def approx(text,pattern,max_distance):
 hits=[]
 for i in range(len(text)):
  for j in range(i+1,len(text)+1):
   if abs(j-i-len(pattern))>max_distance:continue
   d=distance(text[i:j],pattern)
   if d<=max_distance:hits.append(dict(start=i,end=j,distance=d))
 return dict(matches=hits)
def bwt(text):
 if not text:return dict(last="",primary=0)
 rows=sorted((text[i:]+text[:i],i) for i in range(len(text)))
 return dict(last="".join(x[-1] for x,i in rows),primary=next(j for j,(_,i) in enumerate(rows) if i==0))
def inverse(last,primary):
 if not last:return dict(text="")
 a=[""]*len(last)
 for _ in last:a=sorted(c+s for c,s in zip(last,a))
 t=a[primary];assert bwt(t)==dict(last=last,primary=primary)
 return dict(text=t)
def P(lhs,*rhs):return dict(lhs=lhs,rhs=list(rhs))
def ll(terminals,nonterminals,start,productions):
 # Fixed-point set equations independently as simultaneous snapshots.
 n=set(nonterminals);t=set(terminals);first={x:{x} for x in t};first.update({x:set() for x in n});follow={x:set() for x in n};follow[start].add("$")
 def seq(rhs,f):
  out=set()
  for s in rhs:
   out|=f[s]-{None}
   if None not in f[s]:return out
  return out|{None}
 while True:
  nex={x:set(v) for x,v in first.items()}
  for p in productions:nex[p["lhs"]]|=seq(p["rhs"],first)
  if nex==first:break
  first=nex
 while True:
  nex={x:set(v) for x,v in follow.items()}
  for p in productions:
   for i,s in enumerate(p["rhs"]):
    if s in n:
     f=seq(p["rhs"][i+1:],first);nex[s]|=f-{None}
     if None in f:nex[s]|=follow[p["lhs"]]
  if nex==follow:break
  follow=nex
 table={}
 for i,p in enumerate(productions):
  f=seq(p["rhs"],first);look=f-{None}
  if None in f:look|=follow[p["lhs"]]
  for v in look:table.setdefault((p["lhs"],v),[]).append(i)
 conflicts=[dict(nonterminal=a,lookahead=b,production_indices=v) for (a,b),v in sorted(table.items()) if len(v)>1]
 return dict(conflict_free=not conflicts,nonterminals=[dict(nonterminal=x,nullable=None in first[x],first=sorted(first[x]-{None}),follow=sorted(follow[x])) for x in sorted(n)],conflicts=conflicts)
def cyk(terminals,nonterminals,start,productions,tokens):
 # Top-down memoized recurrence, exact integer counts and deterministic production/split witness.
 @lru_cache(None)
 def parse(symbol,i,j):
  count=0;first=None
  for p,r in enumerate(productions):
   if r["lhs"]!=symbol:continue
   rhs=r["rhs"];root=dict(production=p,start=i,end=j)
   if not rhs and i==j:count+=1;first=first or [root]
   if len(rhs)==1 and j==i+1 and tokens[i]==rhs[0]:count+=1;first=first or [root]
   if len(rhs)==2:
    for k in range(i+1,j):
     a,L=parse(rhs[0],i,k);b,R=parse(rhs[1],k,j)
     if a and b:count+=a*b;first=first or [root]+L+R
  return count,first
 count,tree=parse(start,0,len(tokens));return dict(parse_count=str(count),witness=tree or [])
def E(a,b,t):return dict(start=a,end=b,text=t)
def merge(base,left,right):
 def conflict(a,b):
  if a["start"]==a["end"]:return b["start"]<=a["start"]<=b["end"]
  if b["start"]==b["end"]:return a["start"]<=b["start"]<=a["end"]
  return max(a["start"],b["start"])<min(a["end"],b["end"])
 c=[dict(left=i,right=j) for j,b in enumerate(right) for i,a in enumerate(left) if a!=b and conflict(a,b)]
 if c:return dict(merged=False,text=None,conflicts=c)
 # apply from rightmost span; offsets stay relative to unchanged prefix.
 t=base;ed=left+[b for b in right if b not in left]
 for x in sorted(ed,key=lambda x:x["start"],reverse=True):t=t[:x["start"]]+x["text"]+t[x["end"]:]
 return dict(merged=True,text=t,conflicts=[])
def mem(left,right,minimum_length):
 o=[]
 for i in range(len(left)):
  for j in range(len(right)):
   for k in range(minimum_length,min(len(left)-i,len(right)-j)+1):
    if left[i:i+k]!=right[j:j+k]:continue
    if i and j and left[i-1]==right[j-1]:continue
    if i+k<len(left) and j+k<len(right) and left[i+k]==right[j+k]:continue
    o.append(dict(left_start=i,right_start=j,length=k))
 return dict(matches=o)
REF=[suffix,multi,unique,palindrome,approx,bwt,inverse,ll,cyk,merge,mem]
LL=dict(terminals=["a","b"],nonterminals=["A","S"],start="S",productions=[P("S","A","b"),P("A","a","A"),P("A")])
CNF=dict(terminals=["a"],nonterminals=["S"],start="S",productions=[P("S","S","S"),P("S","a")],tokens=["a"]*4)
S=[dict(text="banana🍌"),dict(text="абаба😀",patterns=["а","аба","😀","аба"]),dict(text="banana"),dict(text="abab"),dict(text="a😀b",pattern="ab",max_distance=1),dict(text="абаб"),dict(last="ббаа",primary=0),LL,CNF,dict(base="a😀bc",left=[E(0,1,"A")],right=[E(2,4,"BC")]),dict(left="aba😀a",right="ba😀",minimum_length=2)]
def strict(a,b):
 assert type(a)==type(b),(a,b)
 if isinstance(a,dict):
  assert a.keys()==b.keys(),(a,b)
  for k in a:strict(a[k],b[k])
 elif isinstance(a,list):
  assert len(a)==len(b),(a,b)
  for x,y in zip(a,b):strict(x,y)
 else:assert a==b,(a,b)
def bundle():
 ports={};data={};steps=[];lines=[];outputs={};want={}
 for i,(op,p,d) in enumerate(zip(OPS,PORTS,S)):
  name="r"+str(i);args={}
  for k,kind in p.items():
   if i==6:continue
   key=f"i{i}_{k}";ports[key]=kind;data[key]=d[k];args[k]=dict(ref="inputs."+key)
  if i==6:args=dict(last=dict(ref="steps.bwt_last"),primary=dict(ref="steps.bwt_primary"))
  steps.append(dict(id=name,use=op+"@1.0.0",**{"with":args}));lines.append("let "+name+"="+op+"@1.0.0("+",".join(k+"=$"+v["ref"] for k,v in args.items())+");");outputs[name]=dict(ref="steps."+name)
  if i==5:
   for field,typ in [("last","string"),("primary","int64")]:
    steps.append(dict(id="bwt_"+field,use="object.get_"+typ+"@1.0.0",**{"with":dict(object=dict(ref="steps.r5"),field=dict(value=field))}))
    lines.append(f'let bwt_{field}=object.get_{typ}@1.0.0(object=$steps.r5,field="{field}");')
  want[name]=REF[i](**(want["r5"] if i==6 else d))
 return dict(schema=1,name="text71",inputs=ports,steps=steps,outputs=outputs),"loom 1;\nformula text71;\n"+"".join(f"input {k}: {v};\n" for k,v in ports.items())+"\n".join(lines)+"\n"+"".join(f"output {k}=$steps.{k};\n" for k in outputs),data,want
def main():
 only=sys.argv[1]=="--oracle-only";cli=sys.argv[1];rng=random.Random(71);good=bad=0
 with tempfile.TemporaryDirectory() as tmp:
  p=Path(tmp);fj=p/"probe.json";ft=p/"probe.loom";fi=p/"input.json"
  def run(i,d,reject=False):
   nonlocal good,bad
   if only:
    if reject:return
    good+=1;return REF[i](**d)
   op=OPS[i]+"@1.0.0";ports=PORTS[i]
   fj.write_text(json.dumps(dict(schema=1,name="probe",inputs=ports,steps=[dict(id="r",use=op,**{"with":{k:dict(ref="inputs."+k) for k in ports}})],outputs=dict(result=dict(ref="steps.r")))))
   ft.write_text("loom 1;\nformula probe;\n"+"".join(f"input {k}: {v};\n" for k,v in ports.items())+"let r="+op+"("+",".join(k+"=$inputs."+k for k in ports)+");\noutput result=$steps.r;\n")
   fi.write_text(json.dumps(d));rs=[subprocess.run([cli,cmd,fp,"--input",fi],stdin=subprocess.DEVNULL,capture_output=True,timeout=30) for cmd,fp in [("run",fj),("run-text",ft)]]
   if reject:
    assert all(x.returncode==1 and not x.stdout.strip() for x in rs),(i,[(x.returncode,x.stderr) for x in rs]);bad+=1;return
   assert all(x.returncode==0 and not x.stderr for x in rs),(i,[(x.returncode,x.stderr) for x in rs]);assert rs[0].stdout==rs[1].stdout
   strict(json.loads(rs[0].stdout)["result"],REF[i](**d));good+=1
  for i,s in enumerate(S):run(i,s)
  # Direct exhaustive all binary strings through length7; test every eighth in native subset.
  serial=0
  for n in range(8):
   for p in it.product("a😀",repeat=n):
    text="".join(p);enc=bwt(text);assert inverse(**enc)["text"]==text
    pal=palindrome(text);c=pal["end_offsets"];assert all(text[a:b]==text[a:b][::-1] for a,b in zip([0]+c,c))
    if serial%8==0:
     for i in (0,2,3,5):run(i,dict(text=text))
     run(6,enc)
    serial+=1
  # Full Cartesian small binary match cases, native sample.
  pool=["".join(p) for n in range(4) for p in it.product("ab",repeat=n)]
  for i,(a,b) in enumerate(it.product(pool,pool)):
   m=mem(a,b,1)
   assert all(a[x["left_start"]:x["left_start"]+x["length"]]==b[x["right_start"]:x["right_start"]+x["length"]] for x in m["matches"])
   if i%8==0:
    run(10,dict(left=a,right=b,minimum_length=1))
    if b:run(4,dict(text=a,pattern=b,max_distance=min(1,len(b)-1)))
  for _ in range(20):
   t="".join(rng.choices(["a","б","😀","\x00","é","e","\u0301"],k=12));patterns=[t[i:i+2] for i in [0,2,5,8]];run(1,dict(text=t,patterns=patterns));run(0,dict(text=t));run(2,dict(text=t))
  for n in range(1,11):
   d=dict(CNF,tokens=["a"]*n);r=cyk(**d);assert int(r["parse_count"])==__import__("math").comb(2*(n-1),n-1)//n;run(8,d)
  d=dict(CNF,tokens=["a"]*64);assert int(cyk(**d)["parse_count"])==__import__("math").comb(126,63)//64;run(8,d)
  run(8,dict(terminals=[],nonterminals=["S"],start="S",productions=[P("S")],tokens=[]))
  run(8,dict(CNF,tokens=[]))
  run(7,dict(LL,productions=[P("S","A"),P("A","A"),P("A","a")]))
  run(7,dict(LL,productions=[P("S","A","a"),P("A","a"),P("A")]))
  for a in range(4):
   for b in range(a,4):
    for c in range(4):
     for d in range(c,4):
      if (a+b+c+d)%4==0:run(9,dict(base="abc",left=[E(a,b,"L")],right=[E(c,d,"R")]))
  run(9,dict(base="abc",left=[E(1,2,"B")],right=[E(1,2,"B")]))
  for i,d in [(0,dict(text="x"*4097)),(1,dict(text="a",patterns=[""])),(1,dict(text="a"*8193,patterns=["a"])),(2,dict(text="x"*4097)),(3,dict(text="x"*1025)),(4,dict(text="a",pattern="a",max_distance=1)),(5,dict(text="x"*4097)),(6,dict(last="bbaa",primary=1)),(6,dict(last="ab",primary=0)),(7,dict(LL,terminals=["$"])),(8,dict(CNF,productions=[P("S","S")])),(8,dict(CNF,productions=[P("S"),P("S","S","S")])),(9,dict(base="abc",left=[E(0,1,"x"),E(1,1,"y")],right=[])),(10,dict(left="x",right="x",minimum_length=0))]:run(i,d,True)
  here=Path(__file__).parent;j,t,d,e=bundle();strict(json.loads((here/"formula.json").read_text()),j);assert (here/"formula.loom").read_text()==t;strict(json.loads((here/"input.json").read_text()),d);strict(json.loads((here/"expected.json").read_text()),e)
  if only:print(f"{good} planned positive references; 255 binary strings,225 binary MEM pairs, Catalan through64, exact 13-step fixture; no native");return
  rs=[subprocess.run([cli,cmd,here/f,"--input",here/"input.json"],stdin=subprocess.DEVNULL,capture_output=True,timeout=30) for cmd,f in [("run","formula.json"),("run-text","formula.loom")]]
  assert all(x.returncode==0 and not x.stderr for x in rs) and rs[0].stdout==rs[1].stdout;strict(json.loads(rs[0].stdout),e)
 print(f"{good} positive, {bad} whole refusals both DSL; 13-step text lab")
if __name__=="__main__":main()
