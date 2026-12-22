import json
from pathlib import Path
import subprocess
import sys
import tempfile

D=Path(__file__).resolve().parent

def presence(row,r):
    xs=set(r["fields"]); n=len(xs.intersection(row))
    return next((status for status,bad in (
          ("required_absent", r["op"]=="requires" and r["fields"][0] in row and n<len(xs)),
          ("choice_count",r["op"]=="exactly_one" and n!=1),
          ("partial_group",r["op"]=="all_or_none" and 0<n<len(xs))) if bad),None)

def arithmetic(row,r):
    names=r["fields"]
    if set(names)-row.keys():
        return "missing_operand"
    values=list(map(row.__getitem__,names))
    if any(type(x) is not int for x in values):
        return "non_integer_operand"
    x,*tail=values
    ok=(x<=tail[0] if r["op"]=="le" else x==sum(tail))
    return None if ok else "false_relation"

def reference(d):
    rows=d["rows"]; limit=d["witness_limit"]; out={}
    for name,key,fn in [("presence","presence_rules",presence),("arithmetic","integer_rules",arithmetic)]:
        rules=d[key]
        bad=[dict(row=i,rule=j,status=status)
             for i,row in enumerate(rows,1) for j,r in enumerate(rules,1)
             for status in [fn(row,r)] if status]
        out[name]=dict(row_count=len(rows),rule_count=len(rules),checked=len(rows)*len(rules),
                       failed_rows=len({item["row"] for item in bad}),failed_checks=len(bad),
                       truncated=len(bad)>limit,issues=bad[:limit])
    return out

def main():
    src=D/"flow.loom"; raw=(D/"input.json").read_bytes(); data=json.loads(raw)
    ws=json.loads((D/"workspace.json").read_bytes())
    assert ws["formula"].encode()==src.read_bytes() and ws["inputs"].encode()==raw
    assert reference(data)==json.loads((D/"expected.json").read_bytes())
    positives=[data,dict(data,rows=data["rows"][::-1]),dict(data,witness_limit=0),dict(data,witness_limit=64),
               dict(data,rows=[]),dict(data,rows=[{} for _ in range(1024)])]
    negatives=[dict(data,rows=[{} for _ in range(1025)]),dict(data,witness_limit=65),
               dict(data,presence_rules=[]),dict(data,integer_rules=[dict(op="le",fields=["a","b","c"])]),
               dict(data,rows=[],presence_rules=[dict(op="requires",fields=["a","a"])]),
               dict(data,integer_rules=[dict(op="le",fields=["é"*65,"result"])]),
               dict(data,presence_rules=data["presence_rules"]+[dict(op="exactly_one",fields=["a","b"],extra=0)])]
    if sys.argv[1:]==["--oracle-only"]:
        assert all(x["failed_checks"]==4 and x["issues"]==[] for x in reference(positives[2]).values())
        assert reference(positives[3])["arithmetic"]["issues"][-1]["status"]=="non_integer_operand"
        assert reference(positives[-1])["arithmetic"]["failed_checks"]==2048
        print("Independent Python oracle matches both handwritten reports, cap-zero and exact dense counts.")
        return
    binary=Path(sys.argv[1]); assert binary.is_absolute()
    def cli(*argv):
        return subprocess.run([binary,*argv],stdin=subprocess.DEVNULL,capture_output=True,timeout=15)
    with tempfile.TemporaryDirectory() as temp:
        compiled=cli("compile-text",src)
        assert compiled.returncode==0 and compiled.stdout,compiled.stderr
        portable,inp=Path(temp)/"flow.json",Path(temp)/"input.json"
        portable.write_bytes(compiled.stdout)
        for denied,group in ((False,positives),(True,negatives)):
            for case in group:
                inp.write_text(json.dumps(case),encoding="utf8")
                a=cli("run-text",src,"--input",inp)
                b=cli("run",portable,"--input",inp)
                if denied:
                    assert a.returncode==b.returncode==1 and not a.stdout and not b.stdout
                else:
                    assert a.returncode==b.returncode==0,(a.stderr,b.stderr)
                    assert a.stdout==b.stdout and json.loads(a.stdout)==reference(case)
    print("Record contract audit: 6 exact positives and 7 no-output refusals, text and portable.")
if __name__=="__main__":
    main()
