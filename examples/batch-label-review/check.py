"""Verify the shortlist with a separate full-matrix Unicode distance oracle."""
import json
from pathlib import Path
import subprocess
import sys
import tempfile

here = Path(__file__).resolve().parent
cli = Path(sys.argv[1]).resolve(strict=True)
flow = here / "flow.loom"
stock = json.loads((here/"input.json").read_text())

def normalized(s):
    return " ".join(s.split()).lower()

def distance(a,b):
    grid = [[i+j for j in range(len(b)+1)] for i in range(len(a)+1)]
    for i,x in enumerate(a,1):
        for j,y in enumerate(b,1):
            grid[i][j] = min(grid[i-1][j]+1, grid[i][j-1]+1, grid[i-1][j-1]+(x!=y))
    return grid[-1][-1]

with tempfile.TemporaryDirectory() as temp:
    d=Path(temp); portable=d/"portable.json"; data=d/"input.json"
    portable.write_bytes(subprocess.check_output([cli,"compile-text",flow],timeout=10))
    def run(v, built=False):
        data.write_text(json.dumps(v),encoding="utf-8")
        return subprocess.run([cli,"run" if built else "run-text",portable if built else flow,"--input",data],capture_output=True,timeout=10)
    def expected(v):
        q=normalized(v["query"])
        scored=[dict(id=r["id"],candidate_normalized=normalized(r["text"]),distance=distance(q,normalized(r["text"]))) for r in v["candidates"]]
        return dict(query_normalized=q,candidates=sorted([r for r in scored if r["distance"]<=v["max_edits"]],key=lambda r:r["distance"]))
    cases=[stock,dict(stock,max_edits=0),dict(stock,candidates=[]),
           dict(stock,candidates=[dict(id=f" X{i} ",text="north labs") for i in range(16)]),
           dict(stock,query="Ёж",candidates=[{"id":"accent","text":"е\u0308ж"},{"id":"lookalike","text":"еж"}])]
    for v in cases:
        for built in (False,True):
            result=run(v,built)
            assert result.returncode==0,result.stderr
            assert json.loads(result.stdout)==expected(v),result.stdout
    assert [r["id"] for r in expected(stock)["candidates"]]==["exact","label-b","label-a","label-z"]
    assert "unrelated" not in [r["id"] for r in expected(stock)["candidates"]]
    for v in [dict(stock,max_edits=-1),dict(stock,max_edits=2049),dict(stock,query="   "),
              dict(stock,candidates=stock["candidates"]*4),
              dict(stock,candidates=[{"id":"same","text":"a"},{"id":"same","text":"b"}]),
              dict(stock,candidates=[{"id":"  ","text":"abc"}]),dict(stock,candidates=[{"id":"x","text":"  "}]),
              dict(stock,candidates=[{"id":"x","text":1}]),dict(stock,candidates=[{"id":7,"text":"a"}])]:
        result=run(v)
        assert result.returncode and not result.stdout, result
print("Exact stable tie order, threshold, untouched IDs, empty/16 cases, negatives, and text/portable parity")
