"""Scratch-only cross-transport parity for compile-only export."""
import hashlib
import http.client
import json
from pathlib import Path
import re
import selectors
import subprocess
import sys
import tempfile

cli=Path(sys.argv[1]).resolve(strict=True)
left="""loom 1; formula count_pair; input n:int64;
let x=integer.add@1.0.0(left=$inputs.n,right=9223372036854775807);
output picked=$steps.x; output literal="retained synthetic plan literal";"""
right="""loom 1; formula clean_pair; input text:string;
let x=text.trim@1.0.0(text=$inputs.text); output picked=$steps.x;"""

with tempfile.TemporaryDirectory() as t:
    t=Path(t)
    def run(*a):
        return subprocess.check_output([cli,*a],timeout=10)
    def stage(name,s):
        src=t/(name+".loom");src.write_text(s)
        pin=json.loads(run("contract-text",src))["plan_hash"]
        sample="SYNTHETIC-SAMPLE-NOT-TRANSMITTED"
        ws=t/(name+".workspace.json")
        raw=json.dumps(dict(format="atomloom.studio.workspace",version=1,formula=s,inputs=sample)).encode()
        ws.write_bytes(raw)
        return dict(name=name,formula=s,expected_plan=pin,output="picked"), [name,ws,hashlib.sha256(raw).hexdigest(),pin,"picked"]
    a,x=stage("number",left);b,y=stage("label",right)
    expected=run("workspace-app-pair","reviewed","--method",*x,"--method",*y).rstrip(b"\n")
    with subprocess.Popen([cli,"studio","--addr","127.0.0.1:0"],cwd=t,stdout=subprocess.PIPE,stderr=subprocess.PIPE) as p:
        try:
            with selectors.DefaultSelector() as wait:
                wait.register(p.stdout,selectors.EVENT_READ)
                assert wait.select(8)
                m=re.fullmatch(rb"AtomLoom Studio: http://127\.0\.0\.1:([1-9][0-9]{0,4})/\n",p.stdout.readline(256))
                assert m
            port=int(m.group(1))
            def call(methods,origin=f"http://127.0.0.1:{port}",path="/api/authoring"):
                c=http.client.HTTPConnection("127.0.0.1",port,timeout=5)
                try:
                    c.request("POST",path,json.dumps(dict(action="export_local_app_pair",name="reviewed",methods=methods)).encode(),
                              {"Content-Type":"application/json","Origin":origin})
                    r=c.getresponse()
                    return r.status,json.loads(r.read(1<<20))
                finally:
                    c.close()
            status,value=call([a,b])
            assert status==200 and set(value)=={"manifest"}
            raw=value["manifest"].encode()
            assert raw==expected and b"9223372036854775807" in raw and b"SYNTHETIC-SAMPLE" not in raw
            assert call([b,a])==(200,value)
            for bad in (dict(b,expected_plan="0"*64),dict(b,output="not_found")):
                status,receipt=call([a,bad]);assert status==422 and set(receipt)=={"error"}
            assert call([a,b],"http://127.0.0.1:7071")[0]==403
            assert call([a,b],path="/api/authoring?")[0]==400
        finally:
            p.terminate()
            try:
                p.communicate(timeout=6)
            except subprocess.TimeoutExpired:
                p.kill()
                p.communicate(timeout=4)
print("Same-origin compile-only Studio returns byte-exact stock pair manifest; rejects stale second method and foreign origin.")
