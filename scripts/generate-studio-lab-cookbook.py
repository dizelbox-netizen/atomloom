#!/usr/bin/env python3
"""Generate the static synthetic Studio Lab Cookbook from exact pinned files.

No native commands, formulas, network, or user data are used. The descriptor
roster is supplied explicitly (e.g. the JSON emitted by an existing trusted
native catalog gate). Raw source/portable/workspace/expected text is preserved.
"""
from __future__ import annotations
import argparse
import hashlib
import json
from pathlib import Path
import re

PIN=re.compile(r"[0-9a-f]{64}")
MAX_FILE=2<<20
KINDS={"bool","string","int64","object","array","records","money","null"}
TOPICS={
 "project-capacity-investment-lab":("Operations research","Compare project capacity investments under a fixed budget and deadline; inspect feasible alternatives and shortlist."),
 "paired-alert-decision-lab":("Model evaluation","Compare paired alert scores, ranking agreement, AUC, Brier evidence and threshold choices on saved cases."),
 "sampled-state-monitoring-research":("Registry monitoring","Inspect saved observation changes, sampling gaps, cutoff uncertainty and per-window review without inferring continuity."),
 "jsonapi-ingestion-triage-lab":("Saved API evidence","Triage synthetic JSON:API source responses against explicit structural evidence; preserve review and refusal records."),
 "saved-document-transfer-lab":("Document integrity","Compare display names, media types, hashes and round trips in saved transfer evidence; classify consistency."),
 "longitudinal-source-registry-research":("Registry reconciliation","Review longitudinal multi-source captures, conflicts, reversals, compatible transition brackets and unpaired identities."),
 "battery-dispatch-tradeoff-lab":("Operations research","Evaluate battery dispatch options using supplied demand, prices and budgets; compare feasibility and exact shortlist."),
 "markov-degradation-burden-lab":("Research analytics","Compare degradation transition models, occupation and burden distributions, first hits and differences hidden by means."),
 "saved-client-release-triage-lab":("Release evidence","Inspect saved client release evidence and classify accepted, refused and unresolved candidates."),
 "survey-joint-design-sensitivity-lab":("Research analytics","Compare survey joint-inclusion designs and exact variance sensitivity against an independent benchmark."),
 "workforce-queue-tradeoff-lab":("Operations research","Evaluate synthetic workforce queue roster tradeoffs and robust feasibility under normal/stress costs."),
 "provider-field-admission-review":("Data quality","Quarantine malformed or duplicate source rows, inspect field-level priority provenance, conflicts and missingness."),
 "fleet-route-capacity-lab":("Operations research","Compare fleet route capacity choices under supplied costs, customer demand and budgets; inspect feasible alternatives."),
}
def require(ok,msg):
    if not ok:raise ValueError(msg)
def digest(raw):return hashlib.sha256(raw).hexdigest()
def no_duplicates(items):
    out={}
    for k,v in items:
        require(k not in out,"duplicate JSON member");out[k]=v
    return out
def forbid_number(_):
    raise ValueError("non-integer or nonfinite JSON number")
def unpack(raw):
    return json.loads(raw.decode("utf-8","strict"),object_pairs_hook=no_duplicates,parse_float=forbid_number,parse_constant=forbid_number)
def compact(value):
    return json.dumps(value,ensure_ascii=False,separators=(",",":"),allow_nan=False)
def raw_file(root,rel):
    require(isinstance(rel,str) and len(rel)<=256 and "\\" not in rel,"bad artifact path")
    parts=rel.split("/")
    require(all(x not in ("",".","..") for x in parts),"unsafe path")
    p=root
    for x in parts:
        p=p/x;require(not p.is_symlink(),"symlink refused")
    require(p.is_file() and p.stat().st_size<=MAX_FILE,"artifact missing or over limit")
    raw=p.read_bytes();require(len(raw)<=MAX_FILE,"artifact size limit")
    return raw
def read_pinned(root,ref,prefix):
    require(set(ref)=={"path","sha256"} and ref["path"].startswith(prefix) and PIN.fullmatch(ref["sha256"]),"bad artifact descriptor")
    raw=raw_file(root,ref["path"])
    require(digest(raw)==ref["sha256"],"artifact hash mismatch: "+ref["path"])
    return raw
def literal_json_kind(value):
    if value is None:return "null"
    if type(value) is bool:return "bool"
    if type(value) is str:return "string"
    if type(value) is int:
        require(-(1<<63)<=value<(1<<63),"literal outside int64 range")
        return "int64"
    if type(value) is list:return "array"
    if type(value) is dict:return "object"
    raise ValueError("unknown literal kind")
def compatible_literal(expected,value):
    shape=literal_json_kind(value)
    if expected=="records":return shape=="array" and all(type(x) is dict for x in value)
    if expected=="money":return shape=="object" and set(value)=={"currency","minor"} and type(value["currency"]) is str and re.fullmatch("[A-Z]{3}",value["currency"]) and type(value["minor"]) is int and -(1<<63)<=value["minor"]<(1<<63)
    return expected==shape
def graph(plan,roster):
    require(type(plan.get("schema")) is int and plan["schema"]==1,"bad portable schema")
    entry=plan.get("entry",plan)
    defs=plan.get("definitions",{})
    require(isinstance(defs,dict),"invalid definitions")
    atoms=set()
    def section(selector,formula,stack):
        require(selector not in stack,"definition cycle")
        inputs=formula["inputs"];known={}
        require(isinstance(inputs,dict) and all(x in KINDS for x in inputs.values()),"bad typed inputs")
        steps=[];raw_steps=formula["steps"]
        require(isinstance(raw_steps,list),"steps required")
        known_ids={x["id"] for x in raw_steps};require(len(known_ids)==len(raw_steps),"duplicate step")
        for step in raw_steps:
            sid,use=step["id"],step["use"]
            control=step.get("control");op=control["op"] if control else None
            require(control is None or (set(control)=={"op"} and op in ("assert","transform")),"unsupported cookbook control")
            if use in defs:
                local=section(use,defs[use],stack|{selector})
                require(len(local["outputs"])==1,"unsupported local output arity")
                native_type=next(iter(local["outputs"].values()))["type"]
                target_ports=local["inputs"].copy()
            else:
                desc=roster.get(use);require(desc is not None and desc["effect"]=="pure" and not desc.get("capabilities"),"unknown or nonpure atom: "+use)
                atoms.add(use);native_type=desc["output"];target_ports=desc["inputs"].copy()
            require(native_type in KINDS and all(t in KINDS for t in target_ports.values()),"unknown port kind")
            expected=target_ports.copy()
            call_targets={k:(k,t) for k,t in target_ports.items()}
            output_type=native_type
            if op=="assert":
                require("when" not in expected,"assert port collision")
                expected["when"]="bool";call_targets["when"]=(None,None)
            elif op=="transform":
                require(expected.get("item")=="object" and "items" not in expected and native_type=="object","unsupported transform target")
                del expected["item"];del call_targets["item"]
                expected["items"]="records";call_targets["items"]=("item","object")
                output_type="records"
            elif use in defs:
                # Cookbook only displays direct calls with a sole object result.
                require(native_type=="object","unsupported direct local output")
            explicit=step.get("depends_on",[])
            wires=step["with"]
            require(isinstance(explicit,list) and len(explicit)==len(set(explicit)) and all(x in known for x in explicit),"bad dependency")
            require(isinstance(wires,dict) and set(wires)==set(expected),"binding port mismatch")
            deps=set(explicit);bindings={}
            for port,v in wires.items():
                require(isinstance(v,dict) and set(v) in ({"ref"},{"value"}),"unrecognized binding")
                if "ref" in v:
                    ref=v["ref"];part=ref.split(".")
                    require(len(part)==2,"unsupported nested reference")
                    if part[0]=="steps":
                        require(part[1] in known,"unknown or forward step reference");deps.add(part[1]);kind=known[part[1]]
                    elif part[0]=="inputs":
                        require(part[1] in inputs,"unknown input reference");kind=inputs[part[1]]
                    else:raise ValueError("unknown reference namespace")
                    require(kind==expected[port],"reference kind mismatch")
                    binding={"ref":ref,"source_type":kind}
                else:
                    require(compatible_literal(expected[port],v["value"]),"literal kind mismatch")
                    binding={"literal":compact(v["value"]),"literal_type":literal_json_kind(v["value"])}
                target_port,target_type=call_targets[port]
                bindings[port]={**binding,"expected_type":expected[port],"target_port":target_port,"target_type":target_type}
            steps.append({"id":sid,"use":use,"output_type":output_type,"control":control,
                          "depends_on":explicit,"dependencies":sorted(deps),"with":bindings,"with_json":compact(wires)})
            known[sid]=output_type
        outputs={}
        for name,v in formula["outputs"].items():
            require(isinstance(v,dict) and set(v)=={"ref"},"unexpected output reference")
            ref=v["ref"];p=ref.split(".")
            typ="unknown"
            if len(p)==2:
                typ=(inputs if p[0]=="inputs" else known if p[0]=="steps" else {}).get(p[1],"unknown")
            require(typ in KINDS,"unknown output reference kind")
            outputs[name]={"type":typ,"ref":ref}
        return {"id":selector,"title":formula.get("name",selector),"inputs":inputs,"outputs":outputs,"steps":steps}
    sections=[section("entry",entry,set())]+[section(k,v,set()) for k,v in sorted(defs.items())]
    return sections,sorted(atoms)
def generate(root,roster_raw,expected_roster_sha256):
    require(PIN.fullmatch(expected_roster_sha256) and digest(roster_raw)==expected_roster_sha256,"descriptor roster hash mismatch")
    ds=unpack(roster_raw);require(isinstance(ds,list),"descriptor list required")
    roster={x["name"]+"@"+x["version"]:x for x in ds};require(len(roster)==len(ds),"duplicate descriptor")
    index=unpack(raw_file(root,"examples/lab-cookbook-index.json"))
    require(set(index)=={"format","version","fixture_kind","labs"} and index["format"]=="atomloom.lab-cookbook" and index["version"]==1 and index["fixture_kind"]=="synthetic","unknown index")
    require(len(index["labs"])==len(TOPICS) and {x["id"] for x in index["labs"]}==set(TOPICS),"unexpected cookbook roster")
    result=[];total=0
    for lab in index["labs"]:
        require(set(lab)=={"id","title","source","portable","plan_sha256","variants"} and PIN.fullmatch(lab["plan_sha256"]),"bad lab")
        ident=lab["id"];prefix="examples/"+ident+"/";topic,summary=TOPICS[ident]
        source=read_pinned(root,lab["source"],prefix);portable=read_pinned(root,lab["portable"],prefix)
        sections,atoms=graph(unpack(portable),roster);entry=sections[0]
        variants=[];seen=set()
        for var in lab["variants"]:
            require(set(var)=={"id","workspace","expected"} and var["id"] not in seen,"bad scenario");seen.add(var["id"])
            workspace=read_pinned(root,var["workspace"],prefix);expected=read_pinned(root,var["expected"],prefix)
            w=unpack(workspace);ex=unpack(expected)
            require(set(w)=={"format","version","formula","inputs"} and w["format"]=="atomloom.studio.workspace" and w["version"]==1 and w["formula"].encode("utf-8")==source,"workspace/source mismatch")
            ins=unpack(w["inputs"].encode("utf-8"))
            require(isinstance(ins,dict) and set(ins)==set(entry["inputs"]) and isinstance(ex,dict) and set(ex)==set(entry["outputs"]),"fixture ports mismatch")
            variants.append({"id":var["id"],"workspace_sha256":var["workspace"]["sha256"],"expected_sha256":var["expected"]["sha256"],"workspace":workspace.decode("utf-8"),"expected":expected.decode("utf-8")})
            total+=1
        result.append({"id":ident,"title":lab["title"],"topic":topic,"summary":summary,
                       "source_sha256":lab["source"]["sha256"],"portable_sha256":lab["portable"]["sha256"],"plan_sha256":lab["plan_sha256"],
                       "source":source.decode("utf-8"),"portable":portable.decode("utf-8"),"inputs":entry["inputs"],"outputs":entry["outputs"],"atoms":atoms,
                       "sections":sections,"variants":variants})
    require(total==41,"unexpected scenario count")
    return (json.dumps({"format":"atomloom.studio.lab-cookbook","version":1,"fixture_kind":"synthetic","labs":result},ensure_ascii=False,separators=(",",":"),allow_nan=False)+"\n").encode("utf-8")
def main():
    p=argparse.ArgumentParser(description=__doc__);p.add_argument("--root",required=True,type=Path);p.add_argument("--roster",required=True,type=Path);p.add_argument("--expected-roster-sha256",required=True);p.add_argument("--output",required=True,type=Path);p.add_argument("--check",action="store_true");a=p.parse_args()
    raw=generate(a.root.resolve(strict=True),a.roster.read_bytes(),a.expected_roster_sha256)
    if a.check:require(a.output.read_bytes()==raw,"static asset drift")
    else:
        require(not a.output.exists(),"refusing to overwrite existing output")
        a.output.write_bytes(raw)
    print("13 labs / 41 scenarios; source-only static catalog SHA256 "+digest(raw))
if __name__=="__main__":main()
