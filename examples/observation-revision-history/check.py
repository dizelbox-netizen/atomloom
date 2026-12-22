import json
from pathlib import Path
import subprocess
import sys
import tempfile

D=Path(__file__).resolve().parent

def reference(data):
    visible=[r for r in data["rows"] if r["available"]<=data["cutoff"]]
    key=lambda r:(r["key"],r["observed"],r["available"])
    out=[]
    for row in sorted(visible,key=key):
        previous=max((r for r in visible if key(r)[:2]==key(row)[:2]
                      and r["available"]<row["available"]),key=key,default=None)
        diff=None if previous is None else row["value"]-previous["value"]
        out.append(dict(row,prior_available=None if previous is None else previous["available"],
                        prior_value=None if previous is None else previous["value"],
                        delta=None if diff is None else str(diff),
                        status="initial" if diff is None else "repeated" if diff==0 else "revised"))
    return {"known":out,"revised":[r for r in out if r["status"]=="revised"]}

def main():
    src=D/"flow.loom"; raw=(D/"input.json").read_bytes(); data=json.loads(raw)
    ws=json.loads((D/"workspace.json").read_bytes())
    assert ws["formula"].encode()==src.read_bytes() and ws["inputs"].encode()==raw
    assert reference(data)==json.loads((D/"expected.json").read_bytes())
    positives=[data,dict(data,rows=data["rows"][::-1]),dict(data,cutoff=2),
               dict(data,cutoff=8),dict(data,cutoff=11),dict(data,rows=[]),
               dict(data,rows=[dict(key="ё",observed=1,available=1,value=0)])]
    negatives=[dict(data,rows=data["rows"]+[data["rows"][0]]),
               dict(data,rows=data["rows"]+[dict(key="tail",observed=20,available=19,value=0)]),
               dict(data,rows=data["rows"]+[dict(key="tail",observed=0,available=99,value=False)]),
               dict(data,rows=data["rows"]+[dict(key="tail",observed=0,available=99,value=0,extra=True)]),
               dict(data,rows=data["rows"]+[dict(key="é"*65,observed=0,available=99,value=0)]),
               dict(data,rows=[dict(key="A",observed=0,available=i,value=0) for i in range(2049)])]
    if sys.argv[1:]==["--oracle-only"]:
        assert reference(positives[1])==reference(data)
        assert [len(reference(x)["known"]) for x in positives]==[5,5,0,3,6,0,1]
        assert reference(positives[4])["revised"][-1]["delta"]=="-9223372036854775800"
        print("Independent Python scans match the five-row golden and three exact cutoff controls.")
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
    print("Observation revisions: 7 exact positives and 6 no-output refusals, text and portable.")
if __name__=="__main__":
    main()
