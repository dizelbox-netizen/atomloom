"""Independent JSON:API triage oracle, saved synthetic evidence only."""
import argparse
from collections import Counter
from copy import deepcopy
from hashlib import sha256
import json
from pathlib import Path
import subprocess
import tempfile
HERE=Path(__file__).resolve().parent
def require(ok,msg):
    if not ok: raise RuntimeError(msg)
def pin(raw): return sha256(raw).hexdigest()

def oracle(sample):
    rows=[]
    for source in sample["sources"]:
        obj=json.loads(source["body"]); primary=obj["data"]
        resources=[primary]+obj.get("included",[])
        ids={(r["type"],r["id"]) for r in resources}
        missing=unmaterialized=0
        for r in resources:
            for rel in r.get("relationships",{}).values():
                if "data" not in rel:
                    unmaterialized+=1; continue
                t=rel["data"]
                ts=t if isinstance(t,list) else ([] if t is None else [t])
                missing+=sum((x["type"],x["id"]) not in ids for x in ts)
        attrs=set(primary.get("attributes",{}));rels=set(primary.get("relationships",{}))
        collisions=[dict(member=k,attribute=k in attrs,relationship=k in rels,reserved_type_or_id=k in {"type","id"}) for k in sorted((attrs&rels)|((attrs|rels)&{"type","id"}))]
        schema=json.loads(source["openapi"])["components"]["schemas"][source["schema_name"]]
        undeclared=[dict(ordinal=i,member=k,locally_declared=False) for i,k in enumerate(schema.get("required",[]),1) if k not in schema.get("properties",{})]
        links=obj["links"];pagination=[]
        for slot in ("first","last","prev","next"):
            if slot in links:
                value=links[slot]
                pagination.append(dict(slot=slot,shape="null" if value is None else "string" if isinstance(value,str) else "object",meta_present=isinstance(value,dict) and "meta" in value))
        classification="refused" if collisions else "review" if missing or unmaterialized or undeclared or "next" not in links else "accepted"
        rows.append(dict(source=source["source"],classification=classification,collision_count=len(collisions),unresolved_links=missing,relationships_without_data=unmaterialized,undeclared_required_count=len(undeclared),next_declared="next" in links,collisions=collisions,unresolved_declarations=undeclared,pagination=pagination))
    return dict(evidence=rows,class_counts=dict(Counter(r["classification"] for r in rows)),**{k:[r for r in rows if r["classification"]==k] for k in ("accepted","review","refused")})

def main():
    p=argparse.ArgumentParser(description=__doc__);p.add_argument("cli",type=Path);p.add_argument("--expected-cli-sha256",required=True)
    args=p.parse_args();cli=args.cli.resolve(strict=True)
    require(pin(cli.read_bytes())==args.expected_cli_sha256,"CLI pin mismatch")
    source,portable,inp,ws=[HERE/n for n in ("flow.loom","flow.loom.json","input.json","workspace.json")]
    ws_raw=ws.read_bytes();w=json.loads(ws_raw)
    require(w["formula"].encode()==source.read_bytes() and w["inputs"].encode()==inp.read_bytes(),"workspace bytes mismatch")
    sample=json.loads(inp.read_bytes());expected=oracle(sample)
    require(expected==json.loads((HERE/"expected.json").read_bytes()),"oracle/golden drift")
    require(expected["class_counts"]=={"accepted":2,"review":4,"refused":1},"fixture class drift")
    with tempfile.TemporaryDirectory(prefix="jsonapi-ingestion-triage-") as td:
        work=Path(td)
        def call(*a,refuse=False):
            r=subprocess.run([str(cli),*(str(x) for x in a)],cwd=work,capture_output=True,timeout=25)
            if refuse:
                require(r.returncode==1 and not r.stdout and b"local-canary" not in r.stderr,"whole refusal "+str(a[0]))
                return json.loads(r.stderr)["code"]
            require(r.returncode==0 and not r.stderr,"native failure "+str(a[0]))
            return r.stdout
        require(json.loads(call("compile-text",source))==json.loads(portable.read_bytes()),"portable AST drift")
        contract=call("contract-text",source)
        require(contract==call("contract",portable)==call("check-workspace",ws,"--expect-workspace",pin(ws_raw)),"contract parity")
        plan=json.loads(contract)["plan_hash"]
        def replay(path,data):
            a=call("run-text",source,"--input",path);b=call("run",portable,"--input",path)
            require(a==b and json.loads(a)==oracle(data),"native/oracle mismatch")
            return a
        require(replay(inp,sample)==call("run-workspace",ws,"--expect-plan",plan,"--expect-workspace",pin(ws_raw)),"workspace replay mismatch")
        call("check-workspace",ws,"--expect-workspace","0"*64,refuse=True)
        call("run-workspace",ws,"--expect-plan","0"*64,"--expect-workspace",pin(ws_raw),refuse=True)
        positive=[]
        d=deepcopy(sample);d["sources"].reverse();positive.append(("permuted",d))
        d=deepcopy(sample);d["sources"]=d["sources"][:2];positive.append(("all_accepted",d))
        d=deepcopy(sample);d["sources"]=d["sources"][-1:];positive.append(("all_refused",d))
        d=deepcopy(sample);row=d["sources"][2];obj=json.loads(row["body"]);obj["included"]=[obj["data"]["relationships"]["owner"]["data"]];row["body"]=json.dumps(obj);positive.append(("resolved",d))
        d=deepcopy(sample);row=d["sources"][5];obj=json.loads(row["body"]);obj["links"]["next"]=None;row["body"]=json.dumps(obj);positive.append(("terminal_declared",d))
        for label,d in positive:
            f=work/(label+".json");f.write_text(json.dumps(d));replay(f,d)
        for label in ("duplicate_source","duplicate_resource","bad_body","bad_next","bad_required","oversize"):
            d=deepcopy(sample);row=d["sources"][0]
            if label=="duplicate_source":d["sources"].append(deepcopy(row))
            elif label=="duplicate_resource":
                obj=json.loads(row["body"]);obj["included"].append(deepcopy(obj["included"][0]));row["body"]=json.dumps(obj)
            elif label=="bad_body":row["body"]="[local-canary"
            elif label=="bad_next":
                obj=json.loads(row["body"]);obj["links"]["next"]={"meta":{}};row["body"]=json.dumps(obj)
            elif label=="bad_required":
                obj=json.loads(row["openapi"]);obj["components"]["schemas"]["Record"]["required"]=["title","title"];row["openapi"]=json.dumps(obj)
            else:d["sources"]=[dict(row,source=str(i)) for i in range(33)]
            f=work/(label+".json");f.write_text(json.dumps(d))
            require(call("run-text",source,"--input",f,refuse=True)==call("run",portable,"--input",f,refuse=True),label)
    print(f"PASS {plan}: six exact independent positives both DSL; Workspace parity; six whole refusals and two stale pin refusals.")
if __name__=="__main__":main()
