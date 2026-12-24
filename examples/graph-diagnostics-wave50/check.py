"""Independent finite graph oracles; no graph library, service, or network."""
from itertools import combinations, permutations, product
from pathlib import Path
from math import factorial
import json
import random
import subprocess
import sys
import tempfile

names = [
    "undirected_cut_failures_int", "undirected_core_numbers_int",
    "undirected_bipartite_witness", "undirected_euler_trail",
    "dag_minimum_chain_cover", "dag_topological_order_count_int",
    "bipartite_minimum_vertex_cover", "directed_immediate_dominators",
    "dag_maximum_antichain",
]
ids = ["cuts", "cores", "colors", "euler", "chains", "schedules", "cover", "dominators", "width"]
ports = [{"nodes":"array","edges":"records"} for _ in names]
ports[6] = {"left":"array","right":"array","edges":"records"}
ports[7]["start"] = "string"

def g(nodes, pairs):
    return {"nodes": list(nodes), "edges": [dict(zip(("from","to"), e)) for e in pairs]}

def b(left, right, pairs):
    return {"left": list(left), "right": list(right), "edges": [dict(zip(("left","right"), e)) for e in pairs]}

def edge_set(inp, undirected=False):
    es = {(x["from"],x["to"]) for x in inp["edges"]}
    return {tuple(sorted(e)) for e in es} if undirected else es

def reachable(nodes, edges, start, directed=False):
    if start not in nodes:
        return set()
    seen = {start}
    # Independent monotone closure, rather than BFS/DFS.
    while True:
        old = seen.copy()
        seen |= {v for u,v in edges if u in old and v in nodes}
        if not directed:
            seen |= {u for u,v in edges if v in old and u in nodes}
        if seen == old:
            return seen

def connected_pairs(nodes, edges):
    return {(u,v) for u,v in combinations(sorted(nodes),2) if v in reachable(nodes,edges,u)}

def cuts(inp):
    nodes = set(inp["nodes"]); es = edge_set(inp, True)
    before = connected_pairs(nodes,es)
    arts = []
    for v in sorted(nodes):
        survivors = nodes - {v}
        rem = {e for e in es if v not in e}
        lost = {e for e in before if v not in e} - connected_pairs(survivors, rem)
        if lost:
            arts.append({"id":v,"separated_surviving_pairs":len(lost)})
    bridges = []
    for e in sorted(es):
        lost = before - connected_pairs(nodes, es-{e})
        if lost:
            bridges.append({"from":e[0],"to":e[1],"separated_pairs":len(lost)})
    return {"connected_pairs":len(before),"articulations":arts,"bridges":bridges}

def core(inp):
    nodes = sorted(inp["nodes"]); es = edge_set(inp,True)
    # Exhaustively inspect every induced subgraph, independently of degree peeling.
    best = dict.fromkeys(nodes,0)
    for n in range(1,len(nodes)+1):
        for sub in combinations(nodes,n):
            chosen=set(sub)
            k=min(sum(v in e and set(e) <= chosen for e in es) for v in sub)
            for v in sub:
                best[v]=max(k,best[v])
    return [{"id":v,"core":best[v]} for v in nodes]

def bipartite_valid(inp, got):
    nodes=sorted(inp["nodes"]); es=edge_set(inp,True)
    exists=any(all(c[nodes.index(u)] != c[nodes.index(v)] for u,v in es)
               for c in product((0,1), repeat=len(nodes)))
    assert set(got)=={"bipartite","colors","odd_cycle"}
    assert type(got["bipartite"]) is bool and got["bipartite"]==exists
    if exists:
        assert not got["odd_cycle"]
        rows=got["colors"]
        assert [r["id"] for r in rows]==nodes and all(set(r)=={"id","color"} and type(r["color"]) is int and r["color"] in (0,1) for r in rows)
        m={r["id"]:r["color"] for r in rows}
        assert all(m[u]!=m[v] for u,v in es)
    else:
        assert not got["colors"]
        cyc=got["odd_cycle"]
        assert len(cyc)>=4 and (len(cyc)-1)%2==1 and cyc[0]==cyc[-1]
        assert len(set(cyc[:-1]))==len(cyc)-1 and set(cyc)<=set(nodes)
        assert all(tuple(sorted(e)) in es for e in zip(cyc,cyc[1:]))

def euler_exists(nodes, es):
    # Independent exhaustive edge-consuming search, used only for <=8-edge graphs.
    def walk(x, rest):
        if not rest: return True
        return any(walk(v if x==u else u, rest-{(u,v)}) for u,v in rest if x in (u,v))
    return bool(not es or any(walk(n,es) for n in nodes))

def euler_valid(inp,got):
    nodes=set(inp["nodes"]);es=edge_set(inp,True)
    odd=sorted(v for v in nodes if sum(v in e for e in es)%2)
    active={v for e in es for v in e}
    status=("empty" if not es else "disconnected" if reachable(nodes,es,min(active)) & active != active
            else "odd_degree" if len(odd) not in (0,2) else "circuit" if not odd else "trail")
    assert set(got)=={"status","trail","odd_vertices"} and got["status"]==status and got["odd_vertices"]==odd
    if len(es)<=8:
        assert euler_exists(nodes,es)==(status in ("empty","trail","circuit"))
    path=got["trail"]
    if status in ("empty","disconnected","odd_degree"): assert not path
    else:
        traversed=[tuple(sorted(e)) for e in zip(path,path[1:])]
        assert len(path)==len(es)+1 and set(path)<=nodes and len(traversed)==len(set(traversed)) and set(traversed)==es
        assert (path[0]==path[-1])==(status=="circuit")

def max_matching(left,right,edges):
    # Exhaustively choose endpoint-disjoint subsets of original edges.
    es=list(edges)
    for n in range(min(len(left),len(right)),0,-1):
        if any(len({u for u,v in sub})==n and len({v for u,v in sub})==n for sub in combinations(es,n)):
            return n
    return 0

def chain_valid(inp,got):
    nodes=set(inp["nodes"]);es=edge_set(inp)
    reach={u:reachable(nodes,es,u,True) for u in nodes}
    def comparable(sub):
        return all(u in reach[v] or v in reach[u] for u,v in combinations(sub,2))
    # Enumerate every possible partition into comparable subsets. Choose the
    # smallest remaining pivot only to avoid duplicate partition orderings.
    def count(remaining):
        if not remaining: return 0
        pivot=min(remaining);others=sorted(remaining-{pivot})
        return min(1+count(remaining-set(sub)-{pivot})
                   for n in range(len(others)+1) for sub in combinations(others,n)
                   if comparable((pivot,*sub)))
    optimum=count(nodes)
    assert set(got)=={"chains","chain_count"} and type(got["chain_count"]) is int
    assert got["chain_count"]==optimum
    chains=got["chains"]
    assert len(chains)==optimum and all(chains)
    assert sorted(v for ch in chains for v in ch)==sorted(nodes)
    assert all(u!=v and v in reach[u] for ch in chains for u,v in zip(ch,ch[1:]))

def topo_count(inp):
    nodes=inp["nodes"];es=edge_set(inp)
    if not es: return factorial(len(nodes))
    if len(nodes)>9: raise ValueError("oracle requires small or edgeless graph")
    return sum(all(p.index(u)<p.index(v) for u,v in es) for p in permutations(nodes))

def cover_valid(inp,got):
    left,right=set(inp["left"]),set(inp["right"]);es={(e["left"],e["right"]) for e in inp["edges"]}
    # Min vertex cover by explicit vertex subset enumeration, not Koenig algorithm.
    tagged=[(0,v) for v in left]+[(1,v) for v in right]
    n=next(n for n in range(len(tagged)+1) if any(all((0,u) in s or (1,v) in s for u,v in es) for s in combinations(tagged,n)))
    assert set(got)=={"cover_size","left_cover","right_cover","matching"} and type(got["cover_size"]) is int and got["cover_size"]==n
    l,r=got["left_cover"],got["right_cover"]
    assert l==sorted(set(l)) and r==sorted(set(r)) and set(l)<=left and set(r)<=right
    assert len(l)+len(r)==n and all(u in l or v in r for u,v in es)
    m=[(e["left"],e["right"]) for e in got["matching"]]
    assert len(m)==n and set(m)<=es and len({u for u,v in m})==n and len({v for u,v in m})==n

def dominators(inp):
    nodes=set(inp["nodes"]);es=edge_set(inp);root=inp["start"]
    reach=reachable(nodes,es,root,True)
    # Remove each possible dominator independently. A strict dominator is a
    # vertex whose removal disconnects the target from the root.
    dom={v:{d for d in reach-{v} if v not in reachable(nodes-{d},es,root,True)} for v in reach}
    out=[]
    for v in sorted(nodes):
        immediate=None
        if v in reach and v!=root:
            candidates=[d for d in dom[v] if dom[v]-{d} <= dom[d]]
            assert len(candidates)==1
            immediate=candidates[0]
        out.append({"id":v,"reachable":v in reach,"immediate_dominator":immediate})
    return out

def antichain_valid(inp,got):
    nodes=set(inp["nodes"]);es=edge_set(inp);reach={u:reachable(nodes,es,u,True) for u in nodes}
    def incomparable(sub):
        return all(u not in reach[v] and v not in reach[u] for u,v in combinations(sub,2))
    n=max(n for n in range(len(nodes)+1) if any(incomparable(s) for s in combinations(nodes,n)))
    assert set(got)=={"width","antichain"} and type(got["width"]) is int and got["width"]==n
    a=got["antichain"]
    assert len(a)==n and a==sorted(set(a)) and set(a)<=nodes and incomparable(a)

def validate(i, inp, got):
    if i==0:
        assert type(got["connected_pairs"]) is int
        assert all(type(row["separated_surviving_pairs"]) is int for row in got["articulations"])
        assert all(type(row["separated_pairs"]) is int for row in got["bridges"])
        assert got==cuts(inp)
    elif i==1:
        assert all(type(row["core"]) is int for row in got)
        assert got==core(inp)
    elif i==2: bipartite_valid(inp,got)
    elif i==3: euler_valid(inp,got)
    elif i==4: chain_valid(inp,got)
    elif i==5: assert type(got) is int and got==topo_count(inp)
    elif i==6: cover_valid(inp,got)
    elif i==7:
        assert all(type(row["reachable"]) is bool for row in got)
        assert got==dominators(inp)
    else: antichain_valid(inp,got)

undirected=g("ECADB",[("D","C"),("B","C"),("A","C"),("B","A")])
dag=g("ECADB",[("C","D"),("A","C"),("B","D"),("A","B")])
dom=g("ECADB",[("A","C"),("C","B"),("B","D"),("A","B"),("B","C"),("C","D"),("E","D")])
dom["start"]="A"
bowtie=g("ECADB",[("A","C"),("B","C"),("C","D"),("C","E")])
sample=[undirected,undirected,undirected,undirected,bowtie,dag,
        b(["L3","L2","L1"],["R2","R1"],[("L2","R2"),("L3","R1"),("L2","R1"),("L1","R1")]),dom,dag]
expected={
    "cuts":{"connected_pairs":6,"articulations":[{"id":"C","separated_surviving_pairs":2}],"bridges":[{"from":"C","to":"D","separated_pairs":3}]},
    "cores":[{"id":v,"core":c} for v,c in zip("ABCDE",[2,2,2,1,0])],
    "colors":{"bipartite":False,"colors":[],"odd_cycle":["B","A","C","B"]},
    "euler":{"status":"trail","trail":["C","A","B","C","D"],"odd_vertices":["C","D"]},
    "chains":{"chain_count":2,"chains":[["A","C","E"],["B","D"]]},
    "schedules":10,
    "cover":{"left_cover":["L2"],"right_cover":["R1"],"cover_size":2,"matching":[{"left":"L1","right":"R1"},{"left":"L2","right":"R2"}]},
    "dominators":[{"id":v,"reachable":v!="E","immediate_dominator":None if v in "AE" else "A"} for v in "ABCDE"],
    "width":{"width":3,"antichain":["B","C","E"]},
}

def bundle():
    inputs={};data={};steps=[];outputs={};lines=["loom 1;","formula graph_wave50;"]
    for ident,ps,inp in zip(ids,ports,sample):
        for k,v in ps.items():
            key=ident+"_"+k;inputs[key]=v;data[key]=inp[k];lines.append(f"input {key}: {v};")
    for ident,op,ps in zip(ids,names,ports):
        op="graph."+op+"@1.0.0"
        steps.append({"id":ident,"use":op,"with":{k:{"ref":"inputs."+ident+"_"+k} for k in ps}})
        outputs[ident]={"ref":"steps."+ident}
        lines.append(f"let {ident} = {op}("+", ".join(f"{k} = $inputs.{ident}_{k}" for k in ps)+");")
    lines.extend(f"output {ident} = $steps.{ident};" for ident in ids)
    return {"schema":1,"name":"graph_wave50","inputs":inputs,"steps":steps,"outputs":outputs},"\n".join(lines)+"\n",data

def main():
    cli=Path(sys.argv[1]).resolve(strict=True);rng=random.Random(19845009)
    count=refused=0
    with tempfile.TemporaryDirectory() as td:
        p=Path(td);j=p/"f.json";t=p/"f.loom";q=p/"input.json"
        def run(i,inp,reject=False):
            nonlocal count,refused
            ps=ports[i];op="graph."+names[i]+"@1.0.0"
            step={"id":"r","use":op,"with":{k:{"ref":"inputs."+k} for k in ps}}
            j.write_text(json.dumps(dict(schema=1,name="probe",inputs=ps,steps=[step],outputs={"report":{"ref":"steps.r"}})))
            t.write_text("loom 1;\nformula probe;\n"+"".join(f"input {k}: {v};\n" for k,v in ps.items())+
                         f"let r = {op}("+",".join(f"{k}=$inputs.{k}" for k in ps)+");\noutput report=$steps.r;\n")
            q.write_text(json.dumps(inp,ensure_ascii=False))
            rs=[subprocess.run([cli,cmd,f,"--input",q],capture_output=True,timeout=30,stdin=subprocess.DEVNULL) for cmd,f in (("run",j),("run-text",t))]
            if reject:
                assert all(r.returncode==1 and not r.stdout.strip() for r in rs),(i,inp,[(r.returncode,r.stderr,r.stdout) for r in rs])
                refused+=1;return
            assert all(not r.returncode and not r.stderr for r in rs),(i,inp,[r.stderr for r in rs])
            assert rs[0].stdout==rs[1].stdout
            got=json.loads(rs[0].stdout)["report"];validate(i,inp,got);count+=1
            return got
        for i,inp in enumerate(sample):
            assert run(i,inp)==expected[ids[i]]
        # Independent explicit-edge cardinality check: there is no equivalent
        # direct path cover of size two in this graph.
        direct_count=len(bowtie["nodes"])-max_matching(bowtie["nodes"],bowtie["nodes"],edge_set(bowtie))
        assert direct_count==3 and expected["chains"]["chain_count"]==2
        # Independent generated cases include isolates, cycles, disconnected components,
        # ties, and DAGs with nontrivial topological orders. Both DSLs must be byte-identical.
        for trial in range(8):
            nodes=list("ABCDéΩ"[:rng.randrange(0,7)])
            pairs=list(combinations(nodes,2))
            undir=g(nodes,[e for e in pairs if rng.random()<.42])
            dag=g(nodes,[e for e in pairs if rng.random()<.4])
            for i,inp in [(0,undir),(1,undir),(2,undir),(3,undir),(4,dag),(5,dag),(8,dag)]:
                got=run(i,inp)
                if trial in (0,3,7):
                    reverse=dict(inp,nodes=inp["nodes"][::-1],edges=inp["edges"][::-1])
                    if i in (0,1,2,3):
                        reverse["edges"]=[{"from":e["to"],"to":e["from"]} for e in reverse["edges"]]
                    assert run(i,reverse)==got
            l=[f"L{k}" for k in range(rng.randrange(0,5))];r=[f"R{k}" for k in range(rng.randrange(0,5))]
            bip=b(l,r,[e for e in product(l,r) if rng.random()<.6]);got=run(6,bip)
            if trial in (0,3,7): assert run(6,dict(bip,left=l[::-1],right=r[::-1],edges=bip["edges"][::-1]))==got
            if not nodes: nodes=["A"]
            d=g(nodes,[e for e in permutations(nodes,2) if rng.random()<.32]);d["start"]=nodes[-1]
            got=run(7,d)
            if trial in (0,3,7): assert run(7,dict(d,nodes=nodes[::-1],edges=d["edges"][::-1]))==got
        run(5,g([f"v{i}" for i in range(18)],[]))
        run(6,b(["same"],["same"],[("same","same")]))
        bad=[
            (0,g(["a","a"],[])),(0,g("ab",[("a","b"),("b","a")])),(0,g("ab",[("a","c")])),
            (1,g("a",[("a","a")])),(1,g(["a",""],[])),(1,g(["a","\uFFFD"],[])),
            (2,g(["x"*129],[])),(2,g("ab",[("a","a")])),
            (3,g([str(i) for i in range(129)],[])),(3,g("ab",[("a","b"),("a","b")])),
            (4,g("ab",[("a","b"),("b","a")])),(5,g("ab",[("a","b"),("b","a")])),
            (5,g([str(i) for i in range(19)],[])),(8,g("ab",[("a","b"),("b","a")])),
            (6,b(["a","a"],["b"],[])),(6,b("a","b",[("a","c")])),
            (6,b("a","b",[("a","b"),("a","b")])),(6,b("a","b",[] )|{"edges":[{"left":"a","right":"b","noise":0}]}),
            (7,g("ab",[])|{"start":"x"}),(7,g([],[])|{"start":"x"}),
            (7,g("ab",[("a","b"),("a","b")])|{"start":"a"}),
            (0,g(["a","b"],[])|{"edges":[{"from":"a","to":"b","extra":True}]}),
        ]
        for i,inp in bad: run(i,inp,True)
        here=Path(__file__).parent;portable,text,data=bundle()
        assert json.loads((here/"formula.json").read_text())==portable and (here/"formula.loom").read_text()==text
        assert json.loads((here/"input.json").read_text())==data and json.loads((here/"expected.json").read_text())==expected
        rs=[subprocess.run([cli,cmd,here/f,"--input",here/"input.json"],capture_output=True,timeout=30,stdin=subprocess.DEVNULL) for cmd,f in (("run","formula.json"),("run-text","formula.loom"))]
        assert all(r.returncode==0 and not r.stderr for r in rs) and rs[0].stdout==rs[1].stdout and json.loads(rs[0].stdout)==expected
    print(f"{count} positive oracle cases, {refused} whole refusals, both DSL; nine-atom exact bundle")
if __name__=="__main__": main()
