import json
from pathlib import Path
import subprocess
import sys
import tempfile

D=Path(__file__).resolve().parent

def reference(d):
    keys=list(dict.fromkeys(r["key"] for port in ("opening","movements","closing") for r in d[port]))
    out=[]
    for key in keys:
        begin=next((r["balance"] for r in d["opening"] if r["key"]==key),None)
        end=next((r["balance"] for r in d["closing"] if r["key"]==key),None)
        changes=[r["delta"] for r in d["movements"] if r["key"]==key]
        net=sum(changes)
        expected=None if begin is None else begin+net
        diff=None if expected is None or end is None else end-expected
        if begin is None:
            status="missing_both" if end is None else "missing_opening"
        elif end is None:
            status="missing_closing"
        else:
            status="agrees" if diff==0 else "disagrees"
        out.append(dict(key=key,opening_balance=begin,closing_balance=end,movement_count=len(changes),
                        movement_total=str(net),expected_closing=None if expected is None else str(expected),
                        difference=None if diff is None else str(diff), status=status))
    return {"audit":out}

def main():
    src=D/"flow.loom"; raw=(D/"input.json").read_bytes(); fixture=json.loads(raw)
    ws=json.loads((D/"workspace.json").read_bytes())
    assert ws["formula"].encode()==src.read_bytes() and ws["inputs"].encode()==raw
    assert reference(fixture)==json.loads((D/"expected.json").read_bytes())
    empty=dict(opening=[],movements=[],closing=[])
    def cap(num):
        return [dict(id=f"m{i}",key="one",delta=-2**63) for i in range(num)]
    positives=[fixture,{k:v[::-1] for k,v in fixture.items()},empty,
               dict(empty,movements=cap(2048)),dict(fixture,movements=[]),
               dict(empty,closing=[dict(key="Ряд",balance=0)])]
    negatives=[dict(fixture,opening=fixture["opening"]+[fixture["opening"][0]]),
               dict(fixture,movements=fixture["movements"]+[dict(id="r1",key="different",delta=0)]),
               dict(fixture,closing=fixture["closing"]+[dict(key="late",balance=True)]),
               dict(fixture,closing=fixture["closing"]+[dict(key="late",balance=None)]),
               dict(empty,movements=cap(2049)),
               dict(empty,opening=[dict(key=str(i),balance=0) for i in range(257)]),
               dict(empty,movements=[dict(id=str(i),key=str(i),delta=0) for i in range(513)]),
               dict(empty,closing=[dict(key="é"*65,balance=0)])]
    if sys.argv[1:]==["--oracle-only"]:
        moved=reference(positives[3])["audit"][0]
        assert moved["movement_count"]==2048 and moved["movement_total"]==str(-(2**74))
        assert reference(positives[-1])["audit"][0]["status"]=="missing_opening"
        print("Independent integer scan matches all six handwritten rows and exact dense negative sum.")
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
    print("Rollforward audit: 6 exact positives and 8 no-output refusals, text and portable.")
if __name__=="__main__":
    main()
