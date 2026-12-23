"""Independent list-search oracle for literal scalar source priority."""
import argparse
import hashlib
import json
from pathlib import Path
import random
import subprocess
import tempfile
HERE=Path(__file__).resolve().parent
MIN,MAX=-(1<<63),(1<<63)-1
def oracle(d):
    out=[]
    for k in sorted({row["key"] for row in d["rows"]},key=str.encode):
        cells=[]
        for rule in sorted(d["rules"],key=lambda r:r["field"].encode()):
            field=rule["field"]
            eligible=[(s,row["values"][field])
                      for s in rule["sources"] for row in d["rows"]
                      if row["key"]==k and row["source"]==s and field in row["values"]
                      and (row["values"][field] is not None or rule["null_policy"]=="prefer")]
            s,v=eligible[0] if eligible else (None,None)
            cells.append(dict(field=field,state=("null" if v is None else "value") if eligible else "missing",
                              source=s,value=v,eligible_count=len(eligible),
                              disagrees=any(type(w)!=type(v) or w!=v for _,w in eligible)))
        out.append(dict(key=k,fields=cells))
    return dict(resolved=out)
def main():
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("cli",type=Path);p.add_argument("--expected-cli-sha256",required=True)
    args=p.parse_args();cli=args.cli.resolve(strict=True)
    assert hashlib.sha256(cli.read_bytes()).hexdigest()==args.expected_cli_sha256
    def call(*argv):return subprocess.run([str(cli),*map(str,argv)],capture_output=True,timeout=20)
    compiled=call("compile-text",HERE/"flow.loom")
    assert compiled.returncode==0 and not compiled.stderr
    assert json.loads(compiled.stdout)==json.loads((HERE/"flow.loom.json").read_bytes())
    fixture=json.loads((HERE/"input.json").read_bytes())
    assert oracle(fixture)==json.loads((HERE/"expected.json").read_bytes())
    good=bad=0
    with tempfile.TemporaryDirectory(prefix="source-resolution-proof-") as tmp:
        path=Path(tmp)/"input.json"
        def check(d,reject=False):
            nonlocal good,bad
            path.write_text(json.dumps(d,separators=(",",":"),ensure_ascii=True),encoding="utf-8")
            a=call("run-text",HERE/"flow.loom","--input",path)
            b=call("run",HERE/"flow.loom.json","--input",path)
            if reject:
                assert a.returncode!=0 and b.returncode!=0 and not a.stdout and not b.stdout
                assert a.stderr==b.stderr
                bad+=1
            else:
                assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr
                assert a.stdout==b.stdout and json.loads(a.stdout)==oracle(d)
                good+=1
        check(fixture)
        check(dict(fixture,rows=[]))
        rng=random.Random(56142)
        for _ in range(30):
            rules=[dict(field="price",kind="int64",null_policy=rng.choice(["skip","prefer"]),sources=["B","A"]),
                   dict(field="ready",kind="bool",null_policy=rng.choice(["skip","prefer"]),sources=["A","B"]),
                   dict(field="title",kind="string",null_policy=rng.choice(["skip","prefer"]),sources=["C","B"])]
            rows=[]
            for k in ["a","Б","🚀","a\u0301","á"]:
                for s in ["A","B","C"]:
                    if rng.randrange(4)==0:continue
                    values={}
                    for rule,choices in zip(rules,[[MIN,MAX,0,None],[False,True,None],["","x","🚀",None]]):
                        if s in rule["sources"] and rng.randrange(3):values[rule["field"]]=rng.choice(choices)
                    rows.append(dict(key=k,source=s,values=values))
            d=dict(rows=rows,rules=rules)
            check(d);rng.shuffle(rows);rng.shuffle(rules);check(d)
        row=dict(key="x",source="A",values={"price":0})
        rule=dict(field="price",kind="int64",null_policy="skip",sources=["A","B"])
        for badrow in (dict(row,source="C"),dict(row,key=""),dict(row,key="\ufffd"),dict(row,values={"price":"1"}),
                       dict(row,values={"price":False}),dict(row,values={"unknown":None}),dict(row,extra=True),row):
            check(dict(rows=[row,badrow],rules=[rule]),True)
        for badrule in (dict(rule,sources=[]),dict(rule,sources=["A","A"]),dict(rule,kind="decimal"),
                        dict(rule,null_policy="other"),dict(rule,extra=1),dict(rule,sources=["B"])):
            check(dict(rows=[row],rules=[badrule]),True)
        check(dict(rows=[row],rules=[rule,rule]),True)
        check(dict(rows=[row],rules=[]),True)
        check(dict(rows=[dict(key="k",source="A",values={"x":"\ufffd"})],
                   rules=[dict(field="x",kind="string",null_policy="skip",sources=["A"])]),True)
        text_rule=dict(field="x",kind="string",null_policy="skip",sources=["A"])
        # ensure_ascii=True emits a valid paired supplementary escape,
        # malformed lone surrogate escape, and literal replacement escape.
        check(dict(rows=[dict(key="🚀",source="A",values={"x":"🚀"})],rules=[text_rule]))
        check(dict(rows=[dict(key="k",source="A",values={"x":"\ud83d"})],rules=[text_rule]),True)
        check(dict(rows=[dict(key="\ude80",source="A",values={"x":"ok"})],rules=[text_rule]),True)
        check(dict(rows=[dict(key="k",source="A",values={"x":"ok","y":None})],
                   rules=[text_rule,dict(field="y",kind="string",null_policy="prefer",sources=["B"])]),True)
        labels=["A"]+[f"S{i:02d}" for i in range(1,17)]
        check(dict(rows=[dict(key="k",source="A",values={"x":"ok"})],
                   rules=[dict(text_rule,sources=labels[:16])]))
        check(dict(rows=[dict(key="k",source="A",values={"x":"ok"})],
                   rules=[dict(text_rule,sources=labels)]),True)
    print(f"PASS {good} exact and {bad} refusals, both native DSL forms")
if __name__=="__main__":
    main()
