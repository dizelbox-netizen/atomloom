import json
from pathlib import Path
import subprocess
import sys
import tempfile

D=Path(__file__).resolve().parent

def reference(d):
    out=[]
    cutoff=d["cutoff"]
    for row in d["expected"]:
        stamps=[r["available"] for r in d["receipts"] if r["available"]<=cutoff
                and (r["key"],r["observed"])==(row["key"],row["observed"])]
        at=min(stamps,default=None)
        if at is None:
            status="missing_as_of" if row["due"]<=cutoff else "pending"
        else:
            status="early" if at<row["opens"] else "late" if at>row["due"] else "on_time"
        out.append(dict(row,first_available=at,offset_from_due=None if at is None else str(at-row["due"]),status=status))
    return {"audit":out,"missing":[r for r in out if r["status"]=="missing_as_of"]}

def main():
    src=D/"flow.loom"; raw=(D/"input.json").read_bytes(); data=json.loads(raw)
    ws=json.loads((D/"workspace.json").read_bytes())
    assert ws["formula"].encode()==src.read_bytes() and ws["inputs"].encode()==raw
    assert reference(data)==json.loads((D/"expected.json").read_bytes())
    bounds=dict(expected=[dict(key="full",observed=-(2**63),opens=-(2**63),due=-(2**63))],
                receipts=[dict(key="full",observed=-(2**63),available=2**63-1)],cutoff=2**63-1)
    positives=[data,dict(data,receipts=data["receipts"][::-1]),dict(data,cutoff=8),dict(data,cutoff=11),
               dict(data,expected=[],receipts=[]),bounds,
               dict(expected=[dict(key="dense",observed=0,opens=1,due=1)],
                    receipts=[dict(key="dense",observed=0,available=i+1) for i in range(2048)],cutoff=1)]
    negatives=[dict(data,receipts=data["receipts"]+[data["receipts"][1]]),
               dict(data,expected=data["expected"]+[data["expected"][1]]),
               dict(data,receipts=data["receipts"]+[dict(key="unknown",observed=0,available=99)]),
               dict(data,receipts=data["receipts"]+[dict(key="ontime",observed=1,available=0)]),
               dict(data,expected=data["expected"]+[dict(key="tail",observed=20,opens=19,due=30)]),
               dict(data,expected=data["expected"]+[dict(key="tail",observed=0,opens=30,due=29)]),
               dict(data,receipts=data["receipts"]+[dict(key="ontime",observed=1,available=False)]),
               dict(positives[-1],receipts=positives[-1]["receipts"]+[dict(key="dense",observed=0,available=2049)])]
    if sys.argv[1:]==["--oracle-only"]:
        assert reference(positives[1])==reference(data)
        assert reference(positives[3])["audit"][4]["status"]=="late"
        assert reference(bounds)["audit"][0]["offset_from_due"]==str(2**64-1)
        assert [r["key"] for r in reference(data)["missing"]]==["missing"]
        print("Independent Python receipt scan matches six handwritten rows, cutoff controls, and full signed spans.")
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
    print("Release deadline audit: 7 exact positives and 8 no-output refusals, text and portable.")
if __name__=="__main__":
    main()
