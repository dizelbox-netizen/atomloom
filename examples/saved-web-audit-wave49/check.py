"""Independent synthetic saved evidence oracle, no live operations."""
import argparse
from collections import Counter
from copy import deepcopy
from email.message import Message
from hashlib import sha256
from html.parser import HTMLParser
import json
from pathlib import Path
import subprocess
import tempfile
HERE=Path(__file__).resolve().parent
def require(x,msg):
    if not x:raise RuntimeError(msg)
class Meta(HTMLParser):
    def __init__(self):
        super().__init__(convert_charrefs=True);self.head=False;self.count=0;self.first=None;self.rows=[]
    def handle_endtag(self,tag):
        if tag=="head":self.head=False
    def handle_starttag(self,tag,attrs):
        if tag=="head":self.head=True
        if tag!="meta":return
        self.count+=1;a=dict(attrs)
        def add(kind,value):
            if value is not None:
                value=value.strip().lower()
                if self.first is None:self.first=value
            self.rows.append(dict(meta_ordinal=self.count,kind=kind,in_head=self.head,charset_present=value is not None,matches_first=None if value is None else value==self.first))
        if "charset" in a:add("direct",a["charset"])
        if a.get("http-equiv","").strip().lower()=="content-type":
            m=Message();m["content-type"]=a["content"];add("legacy",m.get_param("charset",header="content-type"))
def oracle(x):
    values=[v.strip().lower() for line in x["x1_values"] for v in line.split(",")];counts=Counter(values)
    rows=[dict(required_ordinal=i,advertised_occurrences=counts[v.strip().lower()],covered=counts[v.strip().lower()]>0) for i,v in enumerate(x["x1_required"],1)]
    media=dict(advertised_count=len(values),distinct_advertised_count=len(counts),duplicate_advertised_count=len(values)-len(counts),covered_required_count=sum(v["covered"] for v in rows),required_count=len(rows),coverage=rows)
    rels=json.loads(x["x2_text"])["data"].get("relationships",{});card=[]
    for i,rule in enumerate(x["x2_rules"],1):
        k,c=rule["relationship"],rule["cardinality"];state="relationship_absent";n=matches=None
        if k in rels:
            state="data_absent"
            if "data" in rels[k]:
                v=rels[k]["data"];state="null" if v is None else "array" if isinstance(v,list) else "object"
                n=0 if v is None else len(v) if isinstance(v,list) else 1;matches=(state=="array")== (c=="to_many")
        card.append(dict(ordinal=i,relationship=k,expected=c,state=state,link_count=n,matches=matches))
    meta=Meta();meta.feed(x["x3_html"]);meta.close()
    schema=json.loads(x["x4_text"])["components"]["schemas"][x["x4_name"]];out=[]
    for k,p in sorted(schema["properties"].items()):
        read=p.get("readOnly",False);write=p.get("writeOnly",False);required=k in schema.get("required",[])
        req=k in x["x4_request"];resp=k in x["x4_response"]
        out.append(dict(field=k,request_present=req,response_present=resp,missing_required_request=required and not read and not req,missing_required_response=required and not write and not resp,read_only_in_request=read and req,write_only_in_response=write and resp))
    return dict(result_1=media,result_2=card,result_3=meta.rows,result_4=out)
def variants(x):
    a=deepcopy(x);a["x1_values"]=[];a["x1_required"]=["application/json"]
    d=json.loads(a["x2_text"]);d["data"]["relationships"]["members"]["data"]=[];a["x2_text"]=json.dumps(d)
    a["x3_html"]="<html><head><meta http-equiv='content-type' content='text/html'><meta charset='UTF-8'></head><body></body></html>"
    a["x4_request"]={"note":0,"secret":None};a["x4_response"]={"id":"fixture","note":False}
    b=deepcopy(x);b["x1_values"]=["text/plain"];b["x1_required"]=[];b["x2_rules"]=[]
    b["x3_html"]="<html><head><meta charset='utf-8' http-equiv='content-type' content='text/html; charset=latin1'></head><body></body></html>"
    b["x4_request"]={};b["x4_response"]={}
    c=deepcopy(x);c["x1_values"]=["Application/JSON"];c["x1_required"]=["application/json"];c["x2_rules"].reverse()
    c["x3_html"]="<html><head><meta charset='utf-8'><meta charset='UTF-8'></head><body></body></html>"
    c["x4_request"]={"id":None,"secret":False,"note":""};c["x4_response"]={"id":None,"secret":False,"note":""}
    return [a,b,c]
def refusals(x):
    cases=[]
    for key,val in [("x1_values",["text/*"]),("x1_required",["Text/Plain","text/plain"]),("x2_rules",[x["x2_rules"][0],x["x2_rules"][0]]),("x3_html","<meta charset=''>"),("x3_html","<meta http-equiv='content-type' content='bad' >"),("x4_request",{str(i):0 for i in range(257)})]:
        d=deepcopy(x);d[key]=val;cases.append(d)
    d=deepcopy(x);s=json.loads(d["x2_text"]);s["data"]["relationships"]["owner"]["data"]="invalid";d["x2_text"]=json.dumps(s);cases.append(d)
    return cases
def main():
    p=argparse.ArgumentParser(description=__doc__);p.add_argument("cli",type=Path);p.add_argument("--expected-cli-sha256",required=True)
    args=p.parse_args();cli=args.cli.resolve(strict=True)
    require(sha256(cli.read_bytes()).hexdigest()==args.expected_cli_sha256,"CLI pin")
    text=HERE/"flow.loom";portable=HERE/"flow.loom.json";sample=json.loads((HERE/"input.json").read_bytes())
    require(oracle(sample)==json.loads((HERE/"expected.json").read_bytes()),"golden drift")
    with tempfile.TemporaryDirectory(prefix="web-audit-wave49-") as td:
        cwd=Path(td)
        def call(*a,refuse=False):
            r=subprocess.run([str(cli),*(str(x) for x in a)],cwd=cwd,capture_output=True,timeout=30)
            if refuse:
                require(r.returncode==1 and not r.stdout,"whole refusal");return json.loads(r.stderr)["code"]
            require(r.returncode==0 and not r.stderr,"CLI failure");return r.stdout
        require(json.loads(call("compile-text",text))==json.loads(portable.read_bytes()),"portable drift")
        for i,x in enumerate([sample]+variants(sample)):
            f=cwd/f"positive-{i}.json";f.write_text(json.dumps(x));a=call("run-text",text,"--input",f);b=call("run",portable,"--input",f)
            require(a==b and json.loads(a)==oracle(x),"oracle drift")
        for i,x in enumerate(refusals(sample)):
            f=cwd/f"negative-{i}.json";f.write_text(json.dumps(x))
            require(call("run-text",text,"--input",f,refuse=True)==call("run",portable,"--input",f,refuse=True),"refusal drift")
    print("PASS Wave49: 4 exact combined cases and 7 whole refusals in both DSLs.")
if __name__=="__main__":main()
