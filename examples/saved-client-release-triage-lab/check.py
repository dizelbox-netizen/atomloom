"""Independent finite saved client release triage oracle, no external operations."""
import argparse
from collections import Counter
from copy import deepcopy
from hashlib import sha256
from html.parser import HTMLParser
import json
from pathlib import Path
import subprocess
import tempfile
HERE=Path(__file__).resolve().parent

def require(ok,msg):
    if not ok:raise RuntimeError(msg)
def pin(raw):return sha256(raw).hexdigest()

class ScriptDeclarations(HTMLParser):
    """Independent parser of the fixture's simple authored HTML script declarations."""
    def __init__(self):
        super().__init__(convert_charrefs=True);self.rows=[]
    def handle_starttag(self,tag,attrs):
        a=dict(attrs)
        if tag=="script" and "src" in a:self.rows.append(a)

def oracle(sample):
    evidence=[]
    for row in sample["releases"]:
        parser=ScriptDeclarations();parser.feed(row["html"]);parser.close()
        first={};script=[]
        for i,a in enumerate(parser.rows,1):
            src=a["src"];state={k:k in a for k in ("async","defer","nomodule")}
            state["type"]=("type" in a,a.get("type"))
            if src not in first:first[src]=(i,state);continue
            old,b=first[src];diff=[k for k in ("async","defer","nomodule","type") if state[k]!=b[k]]
            if diff:script.append(dict(script_ordinal=i,first_same_src_ordinal=old,different_authored_attributes=diff))
        cookie=[];seen={};counts=Counter()
        for i,raw in enumerate(json.loads(row["cookies"])["set_cookie"],1):
            name=raw.split(";",1)[0].split("=",1)[0].strip(" \t")
            seen.setdefault(name,i);counts[name]+=1
            if counts[name]>1:cookie.append(dict(ordinal=i,first_name_ordinal=seen[name],name_occurrence=counts[name]))
        graph=json.loads(row["graphql"]);line_issues=[];col_issues=[]
        for i,r in enumerate(graph["errors"],1):
            for j,p in enumerate(r.get("locations",[]),1):
                line,col=p["line"],p["column"]
                state="line_outside" if line>len(graph["max_columns"]) else "column_outside" if col>graph["max_columns"][line-1] else "within_supplied_bounds"
                rec=dict(error_ordinal=i,location_ordinal=j,line=line,column=col,state=state)
                if state=="line_outside":line_issues.append(rec)
                elif state=="column_outside":col_issues.append(rec)
        locations=line_issues+col_issues
        schema=json.loads(row["openapi"])["components"]["schemas"][row["schema_name"]]
        missing=[dict(ordinal=i,member=k,example_member_present=False,example_member_null=False) for i,k in enumerate(schema.get("required",[]),1) if k not in schema["example"]]
        cls="refused" if script or missing else "review" if cookie or locations else "accepted"
        evidence.append(dict(release=row["release"],classification=cls,script_conflict_count=len(script),cookie_repetition_count=len(cookie),location_issue_count=len(locations),missing_example_count=len(missing),script_conflicts=script,cookie_repetitions=cookie,location_issues=locations,missing_examples=missing))
    return dict(evidence=evidence,class_counts=dict(Counter(r["classification"] for r in evidence)),**{k:[r for r in evidence if r["classification"]==k] for k in ("accepted","review","refused")})

def main():
    p=argparse.ArgumentParser(description=__doc__);p.add_argument("cli",type=Path);p.add_argument("--expected-cli-sha256",required=True)
    args=p.parse_args();cli=args.cli.resolve(strict=True)
    require(pin(cli.read_bytes())==args.expected_cli_sha256,"CLI pin mismatch")
    source=HERE/"flow.loom";portable=HERE/"flow.loom.json";inp=HERE/"input.json"
    sample=json.loads(inp.read_bytes());expected=oracle(sample)
    require(expected==json.loads((HERE/"expected.json").read_bytes()),"golden drift")
    require(expected["class_counts"]=={"accepted":2,"review":3,"refused":3},"fixture class drift")
    with tempfile.TemporaryDirectory(prefix="saved-client-release-triage-") as td:
        work=Path(td)
        def call(*a,refuse=False):
            r=subprocess.run([str(cli),*(str(x) for x in a)],cwd=work,capture_output=True,timeout=30)
            if refuse:
                require(r.returncode==1 and not r.stdout and b"local-canary" not in r.stderr,"whole refusal")
                return json.loads(r.stderr)["code"]
            require(not r.returncode and not r.stderr,"native failure "+str(a[0]))
            return r.stdout
        require(call("compile-text",source)==portable.read_bytes(),"portable byte drift")
        contract=call("contract-text",source);require(contract==call("contract",portable),"contract parity")
        plan=json.loads(contract)["plan_hash"]
        def replay(path,data):
            a=call("run-text",source,"--input",path);b=call("run",portable,"--input",path)
            require(a==b and json.loads(a)==oracle(data),"native/oracle mismatch")
            return a
        replay(inp,sample)
        for name in ("workspace.json","workspace-review.json","workspace-policy-refusal.json"):
            ws=HERE/name;raw=ws.read_bytes();w=json.loads(raw)
            require(w["formula"].encode()==source.read_bytes(),"workspace formula drift")
            data=json.loads(w["inputs"]);f=work/"workspace-input.json";f.write_text(w["inputs"])
            require(contract==call("check-workspace",ws,"--expect-workspace",pin(raw)),"workspace contract")
            require(replay(f,data)==call("run-workspace",ws,"--expect-plan",plan,"--expect-workspace",pin(raw)),"workspace parity")
        ws=HERE/"workspace.json";call("check-workspace",ws,"--expect-workspace","0"*64,refuse=True)
        call("run-workspace",ws,"--expect-plan","0"*64,"--expect-workspace",pin(ws.read_bytes()),refuse=True)
        variants=[]
        d=deepcopy(sample);d["releases"].reverse();variants.append(d)
        d=deepcopy(sample);d["releases"]=d["releases"][:2];variants.append(d)
        d=deepcopy(sample);d["releases"]=d["releases"][-3:];variants.append(d)
        d=deepcopy(sample);d["releases"][-1]["html"]=d["releases"][0]["html"];d["releases"][-1]["openapi"]=d["releases"][0]["openapi"];variants.append(d)
        for i,d in enumerate(variants):
            f=work/f"variant-{i}.json";f.write_text(json.dumps(d));replay(f,d)
        for label in ("duplicate","cookie_malformed","location_malformed","script_malformed","example_malformed","oversize"):
            d=deepcopy(sample);row=d["releases"][0]
            if label=="duplicate":d["releases"].append(deepcopy(row))
            elif label=="cookie_malformed":row["cookies"]=json.dumps({"set_cookie":["local-canary bad=x"]})
            elif label=="location_malformed":row["graphql"]=json.dumps({"errors":[{"locations":[{"line":0,"column":1}]}],"max_columns":[4]})
            elif label=="script_malformed":row["html"]="<script src=''></script>"
            elif label=="example_malformed":obj=json.loads(row["openapi"]);obj["components"]["schemas"]["Fixture"]["example"]=[];row["openapi"]=json.dumps(obj)
            else:d["releases"]=[dict(row,release=str(i)) for i in range(25)]
            f=work/(label+".json");f.write_text(json.dumps(d))
            require(call("run-text",source,"--input",f,refuse=True)==call("run",portable,"--input",f,refuse=True),label)
    print(f"PASS {plan}: independent saved-client release evidence, 3 Workspace variants, 4 modified input cases, 6 whole refusals, 2 stale pin refusals.")
if __name__=="__main__":main()
