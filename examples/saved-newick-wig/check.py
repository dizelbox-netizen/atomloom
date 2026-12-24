"""Independent nested-tree serialization and integer fixedStep header/position oracle."""
import hashlib,json,random,subprocess,sys,tempfile
from pathlib import Path
if not __debug__ or len(sys.argv)!=3:raise SystemExit("usage: python -B check.py CLI EXPECTED_SHA256")
cli=Path(sys.argv[1]).resolve(strict=True);assert hashlib.sha256(cli.read_bytes()).hexdigest()==sys.argv[2]
here=Path(__file__).resolve().parent
MAX=(1<<63)-1;MIN=-(1<<63)
# Independent nested Python tree representation, not the implementation's input rows.
# Each tuple has label and a list of child tuples.
def newick(tree):
    name,children=tree
    return ("("+",".join(map(newick,children))+")" if children else "")+name
def flatten(tree):
    rows=[]
    def preorder(node,parent):
        name,children=node;i=len(rows)
        rows.append(dict(parent=parent,label=name))
        for child in children:preorder(child,i)
    preorder(tree,-1)
    return rows
def deep(depth):
    t=("tip",[])
    for _ in range(depth-1):t=("",[t,("side",[])])
    return t
def wig(blocks):
    return "".join("fixedStep chrom={chrom} start={start:d} step={step:d} span={span:d}\n".format(**r)+"".join(f"{v:d}\n" for v in r["samples"]) for r in blocks)
def block(chrom,start,step,span,samples):return dict(chrom=chrom,start=start,step=step,span=span,samples=samples)
def last(r):return r["start"]+(len(r["samples"])-1)*r["step"]+r["span"]-1
assert newick(("Root",[("A",[]),("B",[])]))=="(A,B)Root"
assert wig([block("chr1",1,2,1,[-3,5])])=="fixedStep chrom=chr1 start=1 step=2 span=1\n-3\n5\n"
exact=refusals=0
with tempfile.TemporaryDirectory(prefix="saved49-proof-") as tmp:
    p=Path(tmp);root=p/"flow.loom";portable=p/"flow.json";inp=p/"input.json"
    def call(*args):return subprocess.run([str(cli),*map(str,args)],capture_output=True,timeout=30,stdin=subprocess.DEVNULL)
    def check(loom,inputs,want=None,reject=False):
        global exact,refusals
        root.write_text(loom);c=call("compile-text",root);assert c.returncode==0 and not c.stderr,c.stderr;portable.write_bytes(c.stdout)
        inp.write_text(json.dumps(inputs));a,b=call("run-text",root,"--input",inp),call("run",portable,"--input",inp)
        if reject:
            assert a.returncode==b.returncode==1 and not a.stdout and not b.stdout and a.stderr==b.stderr,(a,b);refusals+=1
        else:
            assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout and json.loads(a.stdout)==want,(a,b,want);exact+=1
    def reader(name):return f"loom 1; formula saved; input text:string; let v=file.decode_{name}@1.0.0(text=$inputs.text); output value=$steps.v;"
    f=(here/"newick.loom").read_text()
    trees=[("leaf",[]),("Root",[("A",[]),("B",[])]),("",[("",[("x",[]),("x",[])]),("y.2",[]),("z-3",[])]),deep(64),("R",[("A",[])]*4095)]
    rng=random.Random(1948)
    for k in range(10):
        def t(depth):
            if depth>=4 or rng.random()<.5:return (f"x{k}",[])
            return ("I" if rng.randrange(2) else "",[t(depth+1) for _ in range(rng.randrange(2,4))])
        trees.append(t(1))
    for t in trees:
        rows=flatten(t);check(f,dict(nodes=rows),dict(nodes=rows,text=newick(t)+";\n"))
    read=reader("newick_labeled_tree")
    over=("R",[("x"*256,[])]*1024)
    for bad in ["",";\n","A;","A;\r\n","(A)R;\n","(A,,B);\n","(A,B;\n","(A,B):1;\n","(A:1,B);\n","'A B';\n","A_B;\n","A;\nB;\n",newick(deep(65))+";\n",newick(("R",[("A",[])]*4096))+";\n",newick(over)+";\n"]:
        check(read,dict(text=bad),reject=True)
    for bad in [[],[dict(parent=-1,label="")],[dict(parent=-1,label="R"),dict(parent=0,label="A")],[dict(parent=0,label="A")],[dict(parent=-1,label="R"),dict(parent=-1,label="A")],[dict(parent=-1,label="R"),dict(parent=0,label="A"),dict(parent=0,label="B"),dict(parent=1,label="C"),dict(parent=1,label="D")],flatten(deep(65)),flatten(over),[dict(parent=-1,label="A",extra=0)]]:
        check(f,dict(nodes=bad),reject=True)
    f=(here/"wig.loom").read_text()
    for v in [[],[block("chr1",1,2,1,[-3,5])],[block("chr1",1,1,1,[MIN,MAX]),block("chrX",9,8,3,[0,-1,0])],[block("chr1",MAX,MAX,1,[1])],[block("chr1",MAX-2,1,2,[0,1])],[block("x",1,1,1,[0]*4096)]]:
        assert all(1<=last(r)<=MAX for r in v)
        check(f,dict(blocks=v),dict(blocks=v,text=wig(v)))
    read=reader("wig_fixed_step_int")
    one=wig([block("chr1",1,2,1,[-3,5])])
    for bad in ["-3\n",one[:-1],one.replace("span=1","span=0"),one.replace("start=1","start=0"),one.replace("step=2","step=+2"),one.replace("span=1",""),one.replace("-3","1.5"),one.replace("-3","1e0"),one.replace("-3","-0"),one.replace("-3",str(MIN-1)),one.replace("\n","\r\n"),one.split("\n",1)[0]+"\n",wig([block("x",MAX,1,1,[0,1])]),wig([block("x",MAX,1,2,[0])]),wig([block("x",1,1,1,[0]*4097)]),wig([block("x"*256,1,1,1,[0])]*1024)]:
        check(read,dict(text=bad),reject=True)
    for bad in [[block("x",0,1,1,[0])],[block("x",1,0,1,[0])],[block("x",1,1,0,[0])],[block("x",1,1,1,[])],[block("x",MAX,1,2,[0])],[block("x",MAX,1,1,[0,1])],[block("x",1,1,1,[0]*4097)],[block("x"*256,1,1,1,[0])]*1024,[block("x",1,1,1,[True])],[dict(block("x",1,1,1,[0]),extra=0)]]:
        check(f,dict(blocks=bad),reject=True)
print(f"PASS {exact} exact roundtrip vectors and {refusals} whole refusals across four codecs, both DSL")
