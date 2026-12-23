"""Actual compile-only two-axis grid, then explicit separate experiment evidence."""
import argparse
import hashlib
import json
from pathlib import Path
import subprocess
import tempfile

HERE=Path(__file__).resolve().parent
sha=lambda b:hashlib.sha256(b).hexdigest()
def main():
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("cli",type=Path)
    p.add_argument("--expected-cli-sha256",required=True)
    a=p.parse_args();cli=a.cli.resolve(strict=True)
    assert sha(cli.read_bytes())==a.expected_cli_sha256
    def cmd(*args,refuse=False):
        r=subprocess.run([str(cli),*map(str,args)],capture_output=True,timeout=20)
        if refuse:
            assert r.returncode and not r.stdout,r
            return json.loads(r.stderr)["code"]
        assert r.returncode==0 and not r.stderr,r
        return json.loads(r.stdout)
    base=HERE/"base.json";request=HERE/"request.json"
    pin=sha(base.read_bytes());reqpin=sha(request.read_bytes());req=json.loads(request.read_bytes())
    def generate(r=request,b=base):
        return cmd("int-literal-grid-candidates",b,"--expect-base",sha(b.read_bytes()),"--request",r,"--expect-request",sha(r.read_bytes()))
    report=generate()
    assert set(report)=={"schema","status","base_sha256","request_sha256","incumbent_plan","axes","candidates"}
    assert report["status"]=="int_literal_grid_candidates" and report["base_sha256"]==pin and report["request_sha256"]==reqpin
    assert report["incumbent_plan"]==req["incumbent_plan"]==cmd("contract",base)["plan_hash"]
    assert report["axes"]==[{"step":"scaled","port":"right","values":[2,3]},{"step":"shifted","port":"right","values":[-1,1]}]
    vals=[(2,-1),(2,1),(3,-1),(3,1)]
    baseline=json.loads(base.read_bytes());paths={};flags=[]
    with tempfile.TemporaryDirectory(prefix="atomloom-compile-grid-") as tmp:
        tmp=Path(tmp)
        for i,(c,v) in enumerate(zip(report["candidates"],vals,strict=True),1):
            assert set(c)=={"id","values","formula_sha256","plan_sha256","formula_json"}
            assert c["id"]==f"candidate{i}" and tuple(c["values"])==v
            want=json.loads(json.dumps(baseline))
            want["steps"][0]["with"]["right"]["value"],want["steps"][1]["with"]["right"]["value"]=v
            doc=c["formula_json"].encode()
            assert sha(doc)==c["formula_sha256"] and json.loads(doc)==want
            q=tmp/(c["id"]+".json");q.write_bytes(doc);paths[c["id"]]=q
            assert cmd("contract",q)["plan_hash"]==c["plan_sha256"] and c["plan_sha256"]!=report["incumbent_plan"]
            flags.extend(["--candidate",c["id"],q,c["formula_sha256"]])
        r=tmp/"req.json"
        reordered=dict(req,axes=[dict(x,values=x["values"][::-1]) for x in req["axes"][::-1]])
        r.write_text(json.dumps(reordered));assert generate(r)["candidates"]==report["candidates"]
        for bad in [dict(req,max_candidates=3),dict(req,incumbent_plan="0"*64),dict(req,axes=[req["axes"][0]]*2),
                    dict(req,axes=[dict(req["axes"][0],values=[0,0]),req["axes"][1]])]:
            r.write_text(json.dumps(bad));cmd("int-literal-grid-candidates",base,"--expect-base",pin,"--request",r,"--expect-request",sha(r.read_bytes()),refuse=True)
        assert cmd("int-literal-grid-candidates",base,"--expect-base","0"*64,"--request",request,"--expect-request",reqpin,refuse=True)=="conflict"
        tie=tmp/"tie.json"
        for order in (flags,sum([flags[i:i+4] for i in range(0,len(flags),4)][::-1],[])):
            result=cmd("experiment-select",HERE/"tie-spec.json",HERE/"tie-validation.json",*order,"--out",tie)
            assert result["selection"]["status"]=="ambiguous" and not tie.exists()
            assert [s["correct"] for s in result["selection"]["scores"]]==[0,2,0,2]
        artifact=tmp/"selected.json"
        selected=cmd("experiment-select",HERE/"contrast-spec.json",HERE/"contrast-validation.json",*flags,"--out",artifact)
        assert selected["selection"]["status"]=="selected" and selected["selection"]["winner"]=="candidate4"
        assert [s["correct"] for s in selected["selection"]["scores"]]==[1,2,0,4]
        apin=selected["artifact_sha256"];assert sha(artifact.read_bytes())==apin
        verified=cmd("experiment-verify",artifact,apin,HERE/"holdout.json")
        assert verified["status"]=="passed" and verified["correct"]==2 and verified["winner"]=="candidate4"
        for signal,correction,result in [(0,(1<<63)-2,(1<<63)-1),(-1,-(1<<63)+2,-(1<<63))]:
            inp=tmp/"input.json";inp.write_text(json.dumps({"signal":signal,"correction":correction}))
            assert cmd("run",paths["candidate4"],"--input",inp)=={"result":result}
    print("PASS four exact tuple plans, two target literals changed only; tie2/2 abstention, contrast4/4 selection; separate exact Min/Max holdout2/2; pins/cap/refusals")
if __name__=="__main__":main()
