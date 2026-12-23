"""Independent synthetic oracle for six reversible row-layout operations."""
import argparse
import hashlib
import json
from pathlib import Path
import random
import subprocess
import tempfile
MIN,MAX=-(1<<63),(1<<63)-1
def rename(d):
    m={x["from"]:x["to"] for x in d["mappings"]}
    return [{m.get(k,k):v for k,v in r.items()} for r in d["rows"]]
def pack(d):
    f=set(d["fields"]);e=d["extras_field"]
    return [{**{k:v for k,v in r.items() if k in f},e:{k:v for k,v in r.items() if k not in f}} for r in d["rows"]]
def unpack(d):
    e=d["extras_field"]
    return [{**{k:v for k,v in r.items() if k!=e},**r[e]} for r in d["rows"]]
def windows(d):
    r=d["rows"];w=d["width"];s=d["stride"]
    return [dict(first=i,end=i+w,rows=r[i:i+w]) for i in range(0,len(r)-w+1,s)]
def canonical(parts):
    return (json.dumps(parts,ensure_ascii=False,separators=(",",":"))
            .replace("&","\\u0026").replace("<","\\u003c").replace(">","\\u003e")
            .replace("\u2028","\\u2028").replace("\u2029","\\u2029"))
def encode(d):
    return [canonical([r[f] for f in d["fields"]]) for r in d["rows"]]
def decode(d):
    return [dict(zip(d["fields"],json.loads(k))) for k in d["keys"]]
OPS=[
 ("records.rename_fields_simultaneous",{"rows":"records","mappings":"records"},rename),
 ("records.pack_extra_fields",{"rows":"records","fields":"array","extras_field":"string"},pack),
 ("records.unpack_extra_fields",{"rows":"records","extras_field":"string"},unpack),
 ("records.enumerate_row_windows",{"rows":"records","width":"int64","stride":"int64"},windows),
 ("records.encode_compound_keys",{"rows":"records","fields":"array","kinds":"array"},encode),
 ("records.decode_compound_keys",{"keys":"array","fields":"array","kinds":"array"},decode)]
def cases(i,r):
    rows=[{k:r.choice([None,False,0,"0"]) for k in "abc" if r.randrange(3)} for _ in range(r.randrange(0,15))]
    if i==0:return dict(rows=rows,mappings=[dict(zip(["from","to"],p)) for p in zip("abc",r.sample(list("abc"),3))])
    if i==1:return dict(rows=rows,fields=r.sample(list("abc"),r.randrange(0,4)),extras_field="extras")
    if i==2:return dict(rows=pack(dict(rows=rows,fields=["a"],extras_field="extras")),extras_field="extras")
    if i==3:return dict(rows=rows,width=r.randrange(1,8),stride=r.randrange(1,8))
    d=dict(rows=[dict(s=r.choice(["","a|b","a<&>","🚀","a\u0301","á","\u2028","a\x00"]),n=r.choice([MIN,MAX,0,1]),b=r.choice([True,False]),z=None) for _ in range(10)],
           fields=["s","n","b","z"],kinds=["string","int64","bool","null"])
    return d if i==4 else dict(keys=encode(d),fields=d["fields"],kinds=d["kinds"])
BAD=[
 dict(rows=[dict(a=1,b=1)],mappings=[{"from":"a","to":"b"}]),
 dict(rows=[dict(extra=None)],fields=[],extras_field="extra"),
 dict(rows=[dict(a=None,extra=dict(a=None))],extras_field="extra"),
 dict(rows=[],width=0,stride=1),
 dict(rows=[dict(x=True)],fields=["x"],kinds=["int64"]),
 dict(keys=["[1e0]"],fields=["x"],kinds=["int64"])]
def main():
    p=argparse.ArgumentParser(description=__doc__);p.add_argument("cli",type=Path);p.add_argument("--expected-cli-sha256",required=True)
    a=p.parse_args();cli=a.cli.resolve(strict=True);assert hashlib.sha256(cli.read_bytes()).hexdigest()==a.expected_cli_sha256
    def call(*v):return subprocess.run([str(cli),*map(str,v)],capture_output=True,timeout=20)
    rng=random.Random(728)
    with tempfile.TemporaryDirectory(prefix="wave8-proof-") as tmp:
        t=Path(tmp);src=t/"f.loom";canonical_path=t/"f.json";data=t/"input.json"
        for i,(name,ports,oracle) in enumerate(OPS):
            src.write_text("loom 1;\nformula proof;\n"+"".join(f"input {k}: {v};\n" for k,v in ports.items())+
                           f"let result = {name}@1.0.0("+",".join(f"{k}=$inputs.{k}" for k in ports)+");\noutput result=$steps.result;\n")
            compiled=call("compile-text",src);assert compiled.returncode==0,compiled.stderr;canonical_path.write_bytes(compiled.stdout)
            for j in range(26):
                d=BAD[i] if j==25 else cases(i,rng);data.write_text(json.dumps(d,separators=(",",":")))
                x=call("run-text",src,"--input",data);y=call("run",canonical_path,"--input",data)
                if j==25:assert x.returncode!=0 and y.returncode!=0 and not x.stdout and not y.stdout
                else:
                    assert x.returncode==y.returncode==0,(name,x.stderr,y.stderr)
                    assert x.stdout==y.stdout and json.loads(x.stdout)==dict(result=oracle(d)),name
            print(name,"PASS 25 exact/1 refusal both DSL")
if __name__=="__main__":main()
