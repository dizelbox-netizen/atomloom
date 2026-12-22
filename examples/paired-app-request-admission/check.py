import copy
import hashlib
import json
from pathlib import Path
import subprocess
import sys
import tempfile

D=Path(__file__).resolve().parent
ROUTE="/review"
LOW,HIGH=-(2**63),2**63-1

def fixture(nullable,cap):
    formula={"schema":1,"name":"review","inputs":{"request":"object"},
          "steps":[{"id":"measure","use":"object.get_int64@1.0.0","with":{
                        "object":{"ref":"inputs.request"},"field":{"value":"n"}}},
                   {"id":"increment","use":"integer.add@1.0.0","with":{
                        "left":{"ref":"steps.measure"},"right":{"value":1}}}],
          "outputs":{"result":{"ref":"steps.increment"}}}
    return {"schema":5,"name":"review","operations":{"local.review@1.0.0":formula},
      "routes":[{"method":"POST","path":ROUTE,"use":"local.review@1.0.0","format":"json","output":"result",
         "request_object":{"request":{"fields":{"note":{"kind":"string","nullable":nullable},
                    "n":{"kind":"int64","nullable":False},
                    "items":{"kind":"records","max_items":cap,"fields":{"id":"int64"}}}}}}]}

def concrete_admission(request,nullable,maximum):
    def integral(v):return type(v) is int and LOW<=v<=HIGH
    if type(request) is not dict or set(request)!={"request"}:
        return False
    row=request["request"]
    if type(row) is not dict or set(row)!={"note","n","items"} or not integral(row["n"]):
        return False
    if not (type(row["note"]) is str or row["note"] is None and nullable):
        return False
    seq=row["items"]
    return type(seq) is list and len(seq)<=maximum and all(
        type(item) is dict and set(item)=={"id"} and integral(item["id"]) for item in seq)

def oracle(suite):
    labels={(True,True):"both_admitted",(True,False):"baseline_only",
            (False,True):"candidate_only",(False,False):"neither_admitted"}
    return [dict(index=i,status=labels[concrete_admission(row,False,2),concrete_admission(row,True,1)])
            for i,row in enumerate(suite["inputs"],1)]

def main():
    raw=(D/"suite.json").read_bytes()
    suite=json.loads(raw)
    expect=json.loads((D/"expected-outcomes.json").read_bytes())
    assert oracle(suite)==expect
    assert suite["inputs"][0]["request"]["n"]==HIGH
    if sys.argv[1:]==["--oracle-only"]:
        assert [row["status"] for row in expect]==["both_admitted","baseline_only","candidate_only","neither_admitted","neither_admitted"]
        print("Independent closed-object admission oracle matches all four ordinal outcomes. No handlers executed.")
        return
    binary=Path(sys.argv[1]); assert binary.is_absolute()
    sha=lambda b:hashlib.sha256(b).hexdigest()
    def cli(*argv,stdin=None):
        return subprocess.run([binary,*argv],input=stdin,capture_output=True,timeout=15)
    with tempfile.TemporaryDirectory() as td:
        root=Path(td)
        def lock(name,app):
            f,l=root/(name+".json"),root/(name+".lock.json")
            f.write_text(json.dumps(app,separators=(",",":")))
            p=cli("app-lock",f)
            assert p.returncode==0 and not p.stderr,p.stderr
            l.write_bytes(p.stdout)
            route=json.loads(p.stdout)["routes"][0]
            return str(f),str(l),sha(p.stdout),route["plan_sha256"]
        m,l,ml,lp=lock("baseline",fixture(False,2))
        n,r,mr,rp=lock("candidate",fixture(True,1))
        assert lp==rp and ml!=mr
        args=["compare-app-request-admission",str(D/"suite.json"),sha(raw),"POST",ROUTE,lp,rp,
              "--baseline",m,l,ml,"--candidate",n,r,mr]
        p=cli(*args)
        assert p.returncode==0 and not p.stderr,p.stderr
        receipt={"schema":1,"status":"compared_admission","method":"POST","path":ROUTE,
                 "baseline_lock_sha256":ml,"candidate_lock_sha256":mr,"baseline_plan_sha256":lp,
                 "candidate_plan_sha256":rp,"suite_sha256":sha(raw),"cases":5,
                 **{status:sum(r["status"]==status for r in expect) for status in
                    ["both_admitted","baseline_only","candidate_only","neither_admitted"]},
                 "outcomes":expect}
        assert receipt==json.loads(p.stdout)
        assert b"fixture-only" not in p.stdout and b"9223372036854775807" not in p.stdout
        # Compare with the established per-request, admission-only command.
        for case in suite["inputs"]:
            data=json.dumps(case).encode()
            for i,(manifest,lockf,lockpin,plan,nullable,maximum) in enumerate(
                    [(m,l,ml,lp,False,2),(n,r,mr,rp,True,1)]):
                old=cli("app-check-request",manifest,"POST",ROUTE,"--lock",lockf,
                        "--lock-sha256",lockpin,"--expect-plan",plan,stdin=data)
                assert (old.returncode==0)==concrete_admission(case,nullable,maximum),i
        for index in (2,5,6,10,14):
            changed=copy.copy(args)
            changed[index]="0"*64
            if index!=2:
                changed[1]=str(root/"not-opened.json")
            denied=cli(*changed)
            assert denied.returncode==1 and not denied.stdout,denied.stdout
            assert json.loads(denied.stderr)["code"]=="conflict"
        malformed=(root/"bad.json")
        malformed.write_bytes(b'{"schema":1,"inputs":[{},false]}')
        changed=copy.copy(args); changed[1:3]=[str(malformed),sha(malformed.read_bytes())]
        denied=cli(*changed)
        assert denied.returncode==1 and not denied.stdout
        assert json.loads(denied.stderr)["code"]=="invalid_input"
    print("Paired locked admission: 5 exact ordinal outcomes, single-case parity, and 6 atomic refusals.")
if __name__=="__main__":
    main()
