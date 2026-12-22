"""Independent bounded connectivity-graph oracle, not an interval sweep."""
import json
from pathlib import Path
import random
import subprocess
import sys
from tempfile import TemporaryDirectory

HERE=Path(__file__).resolve().parent
MAX=2**63-1
MIN=-MAX-1


def row(group,id,start,end):
    return dict(group=group,id=id,start=start,end=end)


MAIN=[
    row("line-a","a-late",12,16),row("line-b","b-extreme-later",0,MAX),
    row("line-a","a-tie-1",0,4),row("line-a","a-tie-2",0,7),
    row("line-b","b-extreme-earlier",MIN,0),
    row("line-a","a-bridge",6,12),row("line-a","a-gap",17,19),
    row("Line-a","capital-separate",7,18),
]


def oracle(rows,touch):
    result=[]
    for group in dict.fromkeys(r["group"] for r in rows):
        grouped=[r for r in rows if r["group"]==group]
        graph=[set() for _ in grouped]
        for i,a in enumerate(grouped):
            for j,b in enumerate(grouped[:i]):
                lo=max(a["start"],b["start"])
                hi=min(a["end"],b["end"])
                if lo<hi or touch and lo==hi:
                    graph[i].add(j)
                    graph[j].add(i)
        seen=set()
        components=[]
        for seed in range(len(grouped)):
            if seed in seen:
                continue
            component=set()
            pending=[seed]
            while pending:
                i=pending.pop()
                if i not in component:
                    component.add(i)
                    pending.extend(graph[i]-component)
            seen.update(component)
            members=[grouped[i] for i in sorted(component,key=lambda i:(grouped[i]["start"],i))]
            components.append(dict(group=group,start=min(r["start"] for r in members),
                                   end=max(r["end"] for r in members),
                                   members=[r["id"] for r in members]))
        result.extend(sorted(components,key=lambda c:c["start"]))
    return result


def output(rows):
    return dict(overlap_only=oracle(rows,False),include_touching=oracle(rows,True))


def seeded():
    rng=random.Random(4019)
    for n in (1,3,4,6,10,12):
        out=[]
        for i in range(n):
            start=rng.randrange(-9,10)
            out.append(row(rng.choice("ABC"),str(i),start,start+rng.randrange(1,9)))
        yield out


def verify(binary,scratch):
    flow=HERE/"flow.loom"
    portable,inputs=scratch/"portable.json",scratch/"inputs.json"

    def cli(*args,denied=False):
        p=subprocess.run([binary,*args],cwd=scratch,stdin=subprocess.DEVNULL,capture_output=True,timeout=20)
        if denied:
            assert p.returncode==1 and not p.stdout,"refusal emitted report"
        else:
            assert p.returncode==0 and not p.stderr,"native invocation failed"
        return p.stdout

    portable.write_bytes(cli("compile-text",flow))

    def run(rows,denied=False):
        inputs.write_text(json.dumps(dict(rows=rows)),encoding="utf8")
        a=cli("run-text",flow,"--input",inputs,denied=denied)
        b=cli("run",portable,"--input",inputs,denied=denied)
        assert a==b
        if not denied:
            assert json.loads(a)==output(rows)

    raw=(HERE/"input.json").read_bytes().decode()
    assert json.loads(raw)==dict(rows=MAIN)
    assert json.loads((HERE/"expected.json").read_bytes())==output(MAIN)
    assert json.loads((HERE/"workspace.json").read_bytes())==dict(
        format="atomloom.studio.workspace",version=1,formula=flow.read_bytes().decode(),inputs=raw)
    for data in (MAIN,list(reversed(MAIN)),[],*seeded()):
        run(data)
    for late in (row("different","a-late",0,1),row("G","bad",0,0),row("G","bad",5,3),
                 row("","bad",0,1),row("G","bad",0,False),
                 row("ё"*33,"long",0,1),dict(row("G","extra",0,1),extra=0)):
        run([*MAIN,late],denied=True)
    run([row(f"g{i}",str(i),0,1) for i in range(129)],denied=True)
    run([row("same",str(i),i,i+1) for i in range(1025)],denied=True)


if __name__=="__main__":
    if sys.argv[1:]==["--oracle-only"]:
        got=output(MAIN)
        assert got==json.loads((HERE/"expected.json").read_bytes())
        assert [r["members"] for r in got["overlap_only"]]==[
            ["a-tie-1","a-tie-2","a-bridge"],["a-late"],["a-gap"],
            ["b-extreme-earlier"],["b-extreme-later"],["capital-separate"]]
        assert [r["members"] for r in got["include_touching"]]==[
            ["a-tie-1","a-tie-2","a-bridge","a-late"],["a-gap"],
            ["b-extreme-earlier","b-extreme-later"],["capital-separate"]]
        print("Independent interval connectivity oracle and exact ordered golden verified.")
    else:
        if len(sys.argv)!=2 or not Path(sys.argv[1]).is_absolute():
            raise SystemExit("usage: check.py /absolute/path/to/atomloom")
        with TemporaryDirectory(prefix="atomloom-coalesce-") as scratch:
            verify(Path(sys.argv[1]),Path(scratch))
        print("Labeled intervals: 9 independent exact text/portable cases and 9 dual no-output refusals.")
