import json
from pathlib import Path
import subprocess
import sys
import tempfile

D=Path(__file__).resolve().parent
LO,HI=-(2**63),2**63-1

def reference(data):
    # Canonical text is independently type-sensitive, unlike Python's
    # built-in False == 0 comparison.
    l={r["sequence"]:json.dumps(r["payload"],sort_keys=True) for r in data["left"]}
    r={r["sequence"]:json.dumps(r["payload"],sort_keys=True) for r in data["right"]}
    left,right=set(l)-set(r),set(r)-set(l)
    both=set(l)&set(r)
    changed={seq for seq in both if l[seq]!=r[seq]}
    status={**dict.fromkeys(left,"left_only"),**dict.fromkeys(right,"right_only"),
            **dict.fromkeys(changed,"changed")}
    cap=data["witness_limit"]
    return {"report":{"same":len(both-changed),"changed":len(changed),
            "left_only":len(left),"right_only":len(right),"truncated":len(status)>cap,
            "witnesses":[dict(sequence=i,status=status[i]) for i in sorted(status)[:cap]]}}

def main():
    src=D/"flow.loom"; raw=(D/"input.json").read_bytes(); data=json.loads(raw)
    ws=json.loads((D/"workspace.json").read_bytes())
    assert ws["formula"].encode()==src.read_bytes() and ws["inputs"].encode()==raw
    assert reference(data)==json.loads((D/"expected.json").read_bytes())
    positives=[data,dict(data,left=data["left"][::-1],right=data["right"][::-1]),
               dict(data,witness_limit=0),dict(data,witness_limit=64),dict(data,left=[],right=[]),
               dict(data,left=[dict(sequence=i,payload=None) for i in range(2048)],right=[],witness_limit=64),
               dict(data,left=[dict(sequence=HI,payload={"x":False,"y":0})],
                    right=[dict(sequence=HI,payload={"y":0,"x":False})],first=HI,last=HI)]
    negatives=[dict(data,left=data["left"]+[data["left"][0]]),
               dict(data,right=data["right"]+[dict(sequence=5)]),
               dict(data,right=data["right"]+[dict(sequence=5,payload=None,extra=1)]),
               dict(data,first=1,last=0),dict(data,last=HI-1),dict(data,witness_limit=65),
               dict(data,witness_limit=-1),
               dict(data,left=[dict(sequence=i,payload=None) for i in range(2049)]),
               dict(data,right=[dict(sequence=0,payload="a"*(1<<20))])]
    if sys.argv[1:]==["--oracle-only"]:
        assert reference(positives[1])==reference(data)
        assert reference(positives[2])["report"]["witnesses"]==[]
        assert reference(positives[5])["report"]["left_only"]==2048
        assert reference(positives[-1])["report"]["same"]==1
        print("Independent typed Python JSON oracle matches golden, reorder, zero and full witness caps.")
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
    print("Sequence reconciliation: 7 exact positives and 9 no-output refusals, text and portable.")
if __name__=="__main__":
    main()
