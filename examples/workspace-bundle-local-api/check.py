"""Actual compile-only workspace export, then separately approved native app run."""
import hashlib
import http.client
import json
from pathlib import Path
import re
import selectors
import subprocess
import sys
from tempfile import TemporaryDirectory

here=Path(__file__).resolve().parent
cli=Path(sys.argv[1]).resolve(strict=True)
source=(here/"flow.loom").read_text()
sentinel="owned-workspace-sample-never-exported"
unselected="owned-runtime-label-never-returned"

def run(*a,data=None,deny=False):
    p=subprocess.run([cli,*a],input=data,capture_output=True,timeout=10)
    if deny:
        assert p.returncode==1 and not p.stdout and sentinel.encode() not in p.stderr
    else:
        assert not p.returncode,p.stderr
    return p.stdout

def pin(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()

with TemporaryDirectory(prefix="owned-bundle-app-") as temp:
    temp=Path(temp); workspace=temp/"draft.workspace.json"; portable=temp/"formula.json"
    portable.write_bytes(run("compile-text",here/"flow.loom"))
    plan=json.loads(run("explain",portable))["hash"]
    def workspace_pin(text, sample=sentinel):
        workspace.write_text(json.dumps(dict(format="atomloom.studio.workspace",version=1,formula=text,inputs=sample)))
        return pin(workspace)
    def export(w,p=plan,output="amount",bundle=True,deny=False):
        return run("workspace-app",workspace,"--expect-workspace",w,"--expect-plan",p,"--output",output,
                   *(["--bundle"] if bundle else []),deny=deny)
    reviewed=workspace_pin(source,json.dumps({"count":-12345,"label":sentinel}))
    manifest=export(reviewed)
    assert export(reviewed)==manifest and sentinel.encode() not in manifest and b"-12345" not in manifest
    assert export(workspace_pin(source,"not even valid input JSON"))==manifest
    export(reviewed,deny=True)
    reviewed=workspace_pin(source)
    export(reviewed,"0"*64,deny=True)
    export(reviewed,output="nonexistent",deny=True)
    export(reviewed,bundle=False,deny=True)
    run("workspace-app",workspace,"--bundle","--expect-workspace",reviewed,"--expect-plan",plan,"--output","amount",deny=True)
    export(workspace_pin(portable.read_text()),deny=True)
    unused=source.replace("entry {","def local.unused@1.0.0 { loom 1; formula unused; output x=1; }\nentry {")
    export(workspace_pin(unused),deny=True)
    reserved=source.replace("local.reviewed_amount@","local.workspace_entry@")
    export(workspace_pin(reserved),deny=True)
    app=temp/"app.json";app.write_bytes(manifest)
    operations=json.loads(manifest)["operations"]
    assert list(operations)==["local.workspace_entry@1.0.0"]
    assert sorted(operations["local.workspace_entry@1.0.0"]["definitions"])==["local.reviewed_amount@1.0.0","local.reviewed_label@1.0.0"]
    assert b"reachable source literal retained" in manifest
    assert json.loads(run("check-app",app))["routes"][0]["plan"]==plan
    lock=temp/"lock.json";lock.write_bytes(run("app-lock",app))
    assert json.loads(run("verify-app-lock",app,"--lock",lock))["status"]=="unchanged"
    payload=json.dumps({"count":9223372036854775800,"label":unselected}).encode()
    assert json.loads(run("app-invoke",app,"POST","/api/run","--lock",lock,"--lock-sha256",pin(lock),"--expect-plan",plan,
                          data=payload))=={"amount":9223372036854775807}
    with subprocess.Popen([cli,"serve",app,"--lock",lock,"--addr","127.0.0.1:0","--announce-address"],
                          cwd=temp,stdout=subprocess.PIPE,stderr=subprocess.PIPE) as proc:
        try:
            with selectors.DefaultSelector() as waiter:
                waiter.register(proc.stdout,selectors.EVENT_READ)
                assert waiter.select(8)
                address=json.loads(proc.stdout.readline(512))["address"]
            assert re.fullmatch(r"127\.0\.0\.1:[1-9][0-9]{0,4}",address)
            http=http.client.HTTPConnection("127.0.0.1",int(address.rsplit(":",1)[1]),timeout=5)
            try:
                http.request("POST","/api/run",payload,{"Content-Type":"application/json"})
                reply=http.getresponse()
                assert reply.status==200 and reply.read(512)==b"9223372036854775807"
            finally:
                http.close()
        finally:
            proc.terminate()
            try:
                proc.communicate(timeout=6)
            except subprocess.TimeoutExpired:
                proc.kill()
                proc.communicate(timeout=4)
print("Two reachable children, pin/shape refusals, stock verified lock, exact MaxInt64 CLI and ephemeral HTTP")
