"""Actual stock ephemeral Studio authoring + explicitly launched package service."""
import argparse
import base64
import copy
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess
import select
import tempfile
import urllib.request
import urllib.error

P=argparse.ArgumentParser(description=__doc__)
P.add_argument("cli",type=Path);P.add_argument("--expected-cli-sha256",required=True)
args=P.parse_args();CLI=args.cli.resolve(strict=True)
sha=lambda b:hashlib.sha256(b).hexdigest()
b64=lambda s:base64.b64encode(s.encode()).decode()
assert sha(CLI.read_bytes())==args.expected_cli_sha256
MAX=9223372036854775807
HERE=Path(__file__).resolve().parent
src=HERE.parent/"watch-worker-service"
schedule=(src/"schedule.loom").read_text()
worker=(src/"worker.loom").read_text()
def call(*args,refuse=False,cwd=None):
 r=subprocess.run([CLI,*args],cwd=cwd,stdin=subprocess.DEVNULL,stdout=subprocess.PIPE,stderr=subprocess.PIPE,timeout=35)
 if refuse:
  assert r.returncode and not r.stdout,r
  return
 assert r.returncode==0 and not r.stderr,r.stderr
 return json.loads(r.stdout)
with tempfile.TemporaryDirectory(prefix="atomloom-service-package-") as tmp:
 root=Path(tmp)
 env={**os.environ,"HOME":str(root),"TMPDIR":str(root)}
 process=subprocess.Popen([CLI,"studio","--addr","127.0.0.1:0"],cwd=root,env=env,stdin=subprocess.DEVNULL,stdout=subprocess.PIPE,stderr=subprocess.PIPE,text=True)
 try:
  assert select.select([process.stdout],[],[],8)[0], "Studio did not announce"
  line=process.stdout.readline().strip()
  m=re.fullmatch(r"AtomLoom Studio: (http://127\.0\.0\.1:[0-9]+/)",line)
  assert m,line
  origin=m[1].rstrip("/")
  opener=urllib.request.build_opener(urllib.request.ProxyHandler({}))
  def post(path,data,expected=200):
   q=urllib.request.Request(origin+path,data=json.dumps(data,ensure_ascii=False,separators=(",",":")).encode(),
      headers={"Content-Type":"application/json","Origin":origin,"Sec-Fetch-Site":"same-origin"})
   try:
    with opener.open(q,timeout=8) as r:
     code=r.status;raw=r.read()
   except urllib.error.HTTPError as e:
    code=e.code;raw=e.read()
   assert code==expected,(code,expected,raw[:300])
   return json.loads(raw)
  def get(path):
   with opener.open(origin+path,timeout=8) as r:return r.read()
  assets=json.loads(get("/api/studio-build"))
  html=get("/");js=get("/studio.js");assert sha(html)==assets["html_sha256"] and sha(js)==assets["js_sha256"]
  assert b"studio-worker-service-build" in html and b"prepare_worker_service" in js
  def inspect(source,sample):
   ins=post("/api/preview",{"formula":source,"inputs":"","execute":False,"contract":True})
   assert "outputs" not in ins and ins["hash"]
   b=json.dumps({"format":"atomloom.studio.workspace","version":1,"formula":source,"inputs":sample},ensure_ascii=False,indent=2)+"\r\n"
   return {"workspace_base64":b64(b),"expected_workspace":sha(b.encode()),"expected_plan":ins["hash"]}
  s=inspect(schedule,'{"state":{"n":0},"config":{},"tick":1,"scheduled_at":0}')
  w=inspect(worker,'{"n":-9223372036854775808}')
  req={"action":"prepare_worker_service","schedule":s,"worker":w,"initial_base64":b64('{"n":9223372036854775807}'),"config_base64":b64(r'{"supp":"\ud83d\ude00","literal":"�","slash":"\\ud800"}'),"settings":{"every_seconds":1,"max_slots":2,"worker_attempts":2,"node":"local-a"}}
  before=set(root.iterdir())
  result=post("/api/authoring",req)
  raw=result["package"].encode();pin=sha(raw)
  assert result["report"]["package_sha256"]==pin and json.loads(raw)["initial"]=={"n":MAX}
  assert json.loads(raw)["config"]=={"supp":"😀","literal":"�","slash":r"\ud800"}
  assert b"-9223372036854775808" not in raw and b"9223372036854775807" in raw
  assert set(root.iterdir())==before
  for change,code in [
   (lambda b:b["schedule"].update(expected_workspace="0"*64),422),
   (lambda b:b["worker"].update(expected_plan="0"*64),422),
   (lambda b:b.update(initial_base64=b64('{"n":1,"n":2}')),422),
   (lambda b:b.update(initial_base64=b64("x"*(131072+1))),413),
   (lambda b:b.update(state_dir="unexpected"),400),
   (lambda b:b["settings"].update(max_slots=33),422),
   (lambda b:b.update(initial_base64=b64(r'{"x":"\ud800"}')),422),
   (lambda b:b.update(config_base64=b64(r'{"x":"\udc00"}')),422),
   (lambda b:b.update(initial_base64="e31="),422),
  ]:
   x=copy.deepcopy(req);change(x);assert "package" not in post("/api/authoring",x,code)
  # Both original hash pins and strict decoded bytes are verified.
  for field,text in [
   ("inputs",r'{"n":1,"x":"\ud800"}'),
   ("formula",worker+r' output extra="\udc00";'),
  ]:
   x=copy.deepcopy(req);blob=json.loads(base64.b64decode(x["worker"]["workspace_base64"]));blob[field]=text
   wire=json.dumps(blob,ensure_ascii=False).encode()
   x["worker"].update(workspace_base64=base64.b64encode(wire).decode(),expected_workspace=sha(wire))
   assert "package" not in post("/api/authoring",x,422)
  x=copy.deepcopy(req);wire=br'{"format":"atomloom.studio.workspace","version":1,"formula":"\ud800","inputs":"{}"}'
  x["worker"].update(workspace_base64=base64.b64encode(wire).decode(),expected_workspace=sha(wire))
  assert "package" not in post("/api/authoring",x,422)
  assert set(root.iterdir())==before
 finally:
  process.terminate();process.communicate(timeout=8)
 package=root/"atomloom-worker-service.json";package.write_bytes(raw)
 store=root/"private-service"
 assert call("watch-worker-service-check",package,"--expect-package",pin)==result["report"]
 assert not store.exists()
 call("watch-worker-service-package",package,"--expect-package","0"*64,"--state-dir",store,refuse=True)
 assert not store.exists()
 tampered=root/"tampered.json";tampered.write_bytes(raw+b" ")
 call("watch-worker-service-package",tampered,"--expect-package",sha(tampered.read_bytes()),"--state-dir",store,refuse=True)
 assert not store.exists()
 report=call("watch-worker-service-package",package,"--expect-package",pin,"--state-dir",store)
 assert report["ticks"]==report["worker_succeeded"]==report["admitted"]==2 and report["schedule_failed"]==0
 state=(store/"state.json").read_bytes()
 data=json.loads(state)["Body"]["Data"]
 admissions=data["jobs/worker-service/v1"]["admissions"]
 assert len(admissions)==2
 for a in admissions:
  p=a["pin"];r=call("queue-result-pinned","--dir",store,"--job",p["job"],"--expect-plan",p["plan_sha256"],"--expect-task",p["task_sha256"])
  assert r["result"]=={"n":MAX} and r["attempt"]==1
 assert call("watch-worker-service-package",package,"--expect-package",pin,"--state-dir",store)==report
 assert (store/"state.json").read_bytes()==state
print("PASS actual native loopback Studio inspected two plans, exact private package generated without execution, twelve no-package refusals, inert CLI check, explicit two-slot service MaxInt64 results and unchanged replay")
