"""Independent actual native compile-only expression candidates and explicit evidence."""
import argparse
import hashlib
import json
from pathlib import Path
import subprocess
import tempfile

HERE=Path(__file__).resolve().parent
sha=lambda b:hashlib.sha256(b).hexdigest()

def main():
    parser=argparse.ArgumentParser(description=__doc__)
    parser.add_argument("cli",type=Path)
    parser.add_argument("--expected-cli-sha256",required=True)
    args=parser.parse_args()
    cli=args.cli.resolve(strict=True)
    assert sha(cli.read_bytes())==args.expected_cli_sha256
    def cmd(*a,refuse=False):
        r=subprocess.run([str(cli),*map(str,a)],capture_output=True,timeout=20)
        if refuse:
            assert r.returncode and not r.stdout,r
            return json.loads(r.stderr)["code"]
        assert r.returncode==0 and not r.stderr,r
        return json.loads(r.stdout)
    raw=(HERE/"goal.json").read_bytes()
    def generate(path):return cmd("literal-expression-candidates",path,"--expect-goal",sha(path.read_bytes()))
    report=generate(HERE/"goal.json")
    assert set(report)=={"schema","goal_sha256","report"} and report["goal_sha256"]==sha(raw)
    r=report["report"]
    assert set(r)=={"schema","catalog_sha256","search_states","candidates"} and len(r["candidates"])==8
    with tempfile.TemporaryDirectory(prefix="atomloom-literal-expression-") as tmp:
        tmp=Path(tmp);flags=[];forms={};shapes=set();winner=None
        for i,c in enumerate(r["candidates"]):
            assert c["id"]==f"candidate{i+1}"
            doc=c["formula_json"].encode();assert sha(doc)==c["formula_sha256"]
            f=json.loads(doc)
            assert f["inputs"]=={"record":"object","baseline":"string"}
            a,b=f["steps"]
            assert a["use"]=="object.get_string@1.0.0" and b["use"]=="time.delta@1.0.0"
            assert a["with"]["object"]=={"ref":"inputs.record"}
            # Independent structural oracle: one of two string values is the getter
            # field, the other becomes the root delta operand, in either order.
            const=a["with"]["field"]
            side=next(k for k,v in b["with"].items() if v=={"ref":"steps.step1"})
            other=b["with"]["start" if side=="end" else "end"]
            if const=={"ref":"inputs.baseline"}:
                field=other["value"];mode="dynamic_field"
            else:
                field=const["value"];mode="literal_field";assert other=={"ref":"inputs.baseline"}
                if field=="observed_at" and side=="end":winner=c["id"]
            shapes.add((field,mode,side))
            assert c["operations"]==["object.get_string@1.0.0","time.delta@1.0.0"]
            path=tmp/(c["id"]+".json");path.write_bytes(doc);forms[c["id"]]=path
            assert cmd("contract",path)["plan_hash"]==c["plan_sha256"]
            flags.extend(["--candidate",c["id"],path,c["formula_sha256"]])
        assert shapes=={(field,mode,side) for field in ("observed_at","reported_at") for mode in ("literal_field","dynamic_field") for side in ("start","end")} and winner
        goal=json.loads(raw)
        reordered=dict(goal,allow=goal["allow"][::-1],literals=goal["literals"][::-1],inputs=dict(reversed(list(goal["inputs"].items()))))
        p=tmp/"reordered.json";p.write_text(json.dumps(reordered));assert generate(p)["report"]==r
        for edit in ({"max_candidates":7},{"max_states":r["search_states"]-1},{"max_calls":4},{"literals":[{"kind":"string","value":"\ud800"}]}):
            p.write_text(json.dumps(dict(goal,**edit)))
            cmd("literal-expression-candidates",p,"--expect-goal",sha(p.read_bytes()),refuse=True)
        assert cmd("literal-expression-candidates",HERE/"goal.json","--expect-goal","0"*64,refuse=True)=="conflict"
        tie=tmp/"tie-artifact.json"
        for order in (flags,sum([flags[i:i+4] for i in range(0,len(flags),4)][::-1],[])):
            t=cmd("experiment-select",HERE/"tie-spec.json",HERE/"tie-validation.json",*order,"--out",tie)
            assert t["selection"]["status"]=="ambiguous" and "winner" not in t["selection"] and not tie.exists()
            scores=[(x["correct"],x["failed"]) for x in t["selection"]["scores"]]
            assert sorted(scores)==[(0,2)]*4+[(2,0)]*4
        artifact=tmp/"selected.json"
        selected=cmd("experiment-select",HERE/"contrast-spec.json",HERE/"contrast-validation.json",*flags,"--out",artifact)
        assert selected["selection"]["status"]=="selected" and selected["selection"]["winner"]==winner
        pin=selected["artifact_sha256"];assert sha(artifact.read_bytes())==pin
        # Native review/verification opens only the caller-pinned artifact first.
        verified=cmd("experiment-verify",artifact,pin,HERE/"holdout.json")
        assert verified["status"]=="passed" and verified["correct"]==2 and verified["wrong"]==verified["failed"]==0
        assert verified["winner"]==winner
        sample=tmp/"input.json"
        for baseline,observed,expect in [("2025-01-05T01:00:00+01:00","2025-01-05T03:00:00+01:00",7200),
                                         ("2025-01-06T04:00:00+02:00","2025-01-06T01:00:00Z",-3600)]:
            sample.write_text(json.dumps({"baseline":baseline,"record":{"observed_at":observed}}))
            assert cmd("run",forms[winner],"--input",sample)=={"result":expect}
    print("PASS eight exact structural candidates, equal fields abstain (4 tied), contrasts select one, untouched offset holdout2/2, signed +7200/-3600; pure compiler pins/limits")
if __name__=="__main__":
    main()
