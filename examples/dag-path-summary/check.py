import itertools
import json
from pathlib import Path
import subprocess
import sys
import tempfile

D=Path(__file__).resolve().parent

def node(i):
    return {"id":i,"duration":0}

def edge(a,b):
    return {"from":a,"to":b}

def answer(lengths):
    return {"summary":{"path_count":str(len(lengths)),"min_hops":min(lengths,default=None),
                       "max_hops":max(lengths,default=None)}}

def oracle(data):
    # Explicit small path enumeration, intentionally not a topological DP.
    outgoing={n["id"]:[] for n in data["nodes"]}
    for e in data["edges"]:
        outgoing[e["from"]].append(e["to"])
    def walk(path):
        if path[-1]==data["target"]:
            yield len(path)-1
        else:
            for child in outgoing[path[-1]]:
                assert child not in path
                yield from walk((*path,child))
    return answer(list(walk((data["start"],))))

def layered(n):
    nodes,edges=[node("source"),node("sink")],[]
    prior=["source"]
    for i in range(n):
        nxt=[f"stage{i}a",f"stage{i}b"]
        nodes.extend(map(node,nxt))
        edges.extend(edge(a,b) for a,b in itertools.product(prior,nxt))
        prior=nxt
    edges.extend(edge(a,"sink") for a in prior)
    return dict(nodes=nodes,edges=edges,start="source",target="sink")

def main():
    flow=D/"flow.loom"; raw=(D/"input.json").read_bytes(); data=json.loads(raw)
    ws=json.loads((D/"workspace.json").read_bytes())
    assert ws["formula"].encode()==flow.read_bytes() and ws["inputs"].encode()==raw
    assert oracle(data)==json.loads((D/"expected.json").read_bytes())
    for i in range(1,8):
        assert oracle(layered(i))==answer([i+1]*(2**i))
    if sys.argv[1:]==["--oracle-only"]:
        assert oracle(dict(data,edges=data["edges"][::-1]))==oracle(data)
        assert oracle(dict(data,target="capture"))==answer([0])
        assert oracle(dict(data,start="publish-preview",target="capture"))==answer([])
        print("Independent path enumeration matches handwritten golden, identity/unreachable, and seven layered combinatorial counts.")
        return
    binary=Path(sys.argv[1]); assert binary.is_absolute()
    def cli(*argv):
        return subprocess.run([binary,*argv],stdin=subprocess.DEVNULL,capture_output=True,timeout=15)
    with tempfile.TemporaryDirectory() as temp:
        portable,inp=Path(temp)/"flow.json",Path(temp)/"input.json"
        built=cli("compile-text",flow)
        assert built.returncode==0 and built.stdout,built.stderr
        portable.write_bytes(built.stdout)
        def run(data,expected):
            inp.write_text(json.dumps(data))
            a=cli("run-text",flow,"--input",inp)
            b=cli("run",portable,"--input",inp)
            if expected is None:
                assert a.returncode==b.returncode==1 and not a.stdout and not b.stdout
            else:
                assert a.returncode==b.returncode==0,(a.stderr,b.stderr)
                assert a.stdout==b.stdout and json.loads(a.stdout)==expected
        for good in (data,dict(data,edges=data["edges"][::-1], nodes=data["nodes"][::-1]),
                     dict(data,target="capture"),
                     dict(data,start="publish-preview",target="capture"),layered(5)):
            run(good,oracle(good))
        run(layered(64),{"summary":{"path_count":str(2**64),"min_hops":65,"max_hops":65}})
        for tail in ([edge("capture","capture")],[data["edges"][0]],[edge("missing","capture")],
                     [edge("other","one"),edge("one","other")],
                     [{"from":"capture","to":"normalize","extra":True}]):
            run(dict(data,nodes=data["nodes"]+[node("other"),node("one")],edges=data["edges"]+tail),None)
        run(dict(data,target="missing"),None)
    print("DAG route summary: 6 exact positives and 6 no-output refusals, text and portable.")

if __name__=="__main__":
    main()
