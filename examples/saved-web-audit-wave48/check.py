"""Independent saved web evidence oracle; no network or raw value reporting."""
import argparse
from collections import defaultdict
from copy import deepcopy
from hashlib import sha256
from html.parser import HTMLParser
from ipaddress import ip_address
import json
from pathlib import Path
import subprocess
import tempfile
HERE=Path(__file__).resolve().parent

def require(ok,msg):
    if not ok:raise RuntimeError(msg)

def authority(value):
    if value.startswith("["):
        host,rest=value[1:].split("]",1);port=rest[1:] if rest else None
        return(str(ip_address(host)),int(port) if port is not None else None)
    host,sep,port=value.partition(":")
    try:host=str(ip_address(host))
    except ValueError:host=host.lower()
    return(host,int(port) if sep else None)

class FocusDeclarations(HTMLParser):
    """Independent parser for explicit well-formed synthetic HTML fixtures."""
    void={"area","base","br","col","embed","hr","img","input","link","meta","param","source","track","wbr"}
    def __init__(self):
        super().__init__(convert_charrefs=True);self.stack=[];self.ordinal=0;self.groups=defaultdict(list)
    def handle_starttag(self,tag,attrs):
        self.ordinal+=1;a=dict(attrs);scope=self.stack[-1][1] if self.stack else (0,"document")
        if tag=="dialog":scope=(self.ordinal,"dialog")
        elif "popover" in a:scope=(self.ordinal,"popover")
        if "autofocus" in a:self.groups[scope].append(self.ordinal)
        if tag not in self.void:self.stack.append((tag,scope))
    def handle_endtag(self,tag):
        if self.stack and self.stack[-1][0]==tag:self.stack.pop()

def oracle(x):
    expected=authority(x["x1_expected"]);obs=[]
    for i,r in enumerate(x["x1_headers"],1):
        name=r["name"].lower()
        if name in ("host",":authority"):
            obs.append(dict(ordinal=i,field_kind="host" if name=="host" else "authority",matches=authority(r["value"])==expected))
    a=dict(host_count=sum(r["field_kind"]=="host" for r in obs),authority_count=sum(r["field_kind"]=="authority" for r in obs),all_supplied_match=all(r["matches"] for r in obs) if obs else None,observations=obs)
    enum=json.loads(x["x2_text"]);known={v["name"]:(i,v["isDeprecated"]) for i,v in enumerate(enum["enumValues"],1)}
    z=[]
    for i,v in enumerate(x["x2_values"],1):
        pos,old=known.get(v,(None,False))
        state="null" if v is None else "unknown" if pos is None else "deprecated" if old else "known"
        z.append(dict(ordinal=i,state=state,declaration_ordinal=pos))
    p=FocusDeclarations();p.feed(x["x3_html"]);p.close()
    focus=[dict(scope_kind=k,scope_element_ordinal=o,autofocus_ordinals=rows) for (o,k),rows in sorted(p.groups.items()) if len(rows)>1]
    doc=json.loads(x["x4_text"]);op=doc["paths"][x["x4_path"]][x["x4_method"].lower()]
    source="operation" if "security" in op else "root" if "security" in doc else "absent"
    choices=op.get("security",doc.get("security",[]));inv=x["x4_inventory"];alts=[]
    for i,req in enumerate(choices,1):
        missing_schemes=set(req)-set(inv)
        missing_scopes=sum(len(set(scopes)-set(inv.get(k,[]))) for k,scopes in req.items())
        alts.append(dict(ordinal=i,required_scheme_count=len(req),present_scheme_count=len(req)-len(missing_schemes),required_scope_count=sum(len(v) for v in req.values()),missing_scope_count=missing_scopes,covers=not missing_schemes and not missing_scopes))
    security=dict(source=source,status="absent" if source=="absent" else "alternatives" if alts else "explicit_empty",any_covered=any(r["covers"] for r in alts) if alts else None,alternatives=alts)
    return dict(result_1=a,result_2=z,result_3=focus,result_4=security)

def variants(sample):
    a=deepcopy(sample);a["x1_expected"]="[2001:db8::1]:8443";a["x1_headers"]=[{"name":":authority","value":"[2001:0db8:0:0:0:0:0:1]:8443"}]
    a["x2_values"]=[None,"UNKNOWN","OLD"];a["x3_html"]="<html><head></head><body><div popover><input autofocus><button autofocus></button><dialog popover autofocus><input autofocus></dialog></div></body></html>"
    d=json.loads(a["x4_text"]);del d["paths"]["/fixture"]["get"]["security"];a["x4_text"]=json.dumps(d);a["x4_inventory"]={}
    b=deepcopy(sample);b["x1_headers"]=[];b["x2_values"]=[];b["x3_html"]="<html><head></head><body><input autofocus></body></html>"
    d=json.loads(b["x4_text"]);d["paths"]["/fixture"]["get"]["security"]=[];b["x4_text"]=json.dumps(d)
    c=deepcopy(b);d=json.loads(c["x4_text"]);del d["paths"]["/fixture"]["get"]["security"];del d["security"];c["x4_text"]=json.dumps(d)
    return [a,b,c]

def refusals(sample):
    cases=[]
    for key,value in [
      ("x1_expected","user@fixture.example"),("x1_headers",[{"name":"host","value":"fixture.example:00080"}]),
      ("x2_values",["bad-token"]),("x2_text",'{"kind":"ENUM","enumValues":[{"name":"A","isDeprecated":false},{"name":"A","isDeprecated":true}]}'),
      ("x3_html","<html><body>"+"<input autofocus>"*129+"</body></html>"),
      ("x4_inventory",{"Unknown":[]}),("x4_inventory",{"OAuth":["read","read"]})]:
        row=deepcopy(sample);row[key]=value;cases.append(row)
    return cases

def main():
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("cli",type=Path);p.add_argument("--expected-cli-sha256",required=True)
    args=p.parse_args();cli=args.cli.resolve(strict=True)
    require(sha256(cli.read_bytes()).hexdigest()==args.expected_cli_sha256,"CLI pin mismatch")
    text=HERE/"flow.loom";portable=HERE/"flow.loom.json"
    sample=json.loads((HERE/"input.json").read_bytes())
    require(oracle(sample)==json.loads((HERE/"expected.json").read_bytes()),"golden drift")
    with tempfile.TemporaryDirectory(prefix="web-audit-wave48-") as td:
        cwd=Path(td)
        def call(*a,refuse=False):
            r=subprocess.run([str(cli),*(str(x) for x in a)],cwd=cwd,capture_output=True,timeout=30)
            if refuse:
                require(r.returncode==1 and not r.stdout,"whole refusal");return json.loads(r.stderr)["code"]
            require(r.returncode==0 and not r.stderr,"CLI failure "+str(a[0]));return r.stdout
        require(json.loads(call("compile-text",text))==json.loads(portable.read_bytes()),"portable drift")
        for i,x in enumerate([sample]+variants(sample)):
            f=cwd/f"positive-{i}.json";f.write_text(json.dumps(x))
            a=call("run-text",text,"--input",f);b=call("run",portable,"--input",f)
            require(a==b and json.loads(a)==oracle(x),"exact oracle drift")
        for i,x in enumerate(refusals(sample)):
            f=cwd/f"negative-{i}.json";f.write_text(json.dumps(x))
            require(call("run-text",text,"--input",f,refuse=True)==call("run",portable,"--input",f,refuse=True),"refusal parity")
    print("PASS Wave48: 4 exact independent positive combined cases both DSL, 7 whole refusals both DSL.")
if __name__=="__main__":main()
