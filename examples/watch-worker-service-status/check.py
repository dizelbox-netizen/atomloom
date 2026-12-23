"""Actual stock CLI committed status with an owned foreground writer held."""
import argparse
import base64
import hashlib
import json
import os
from pathlib import Path
import re
import select
import shutil
import signal
import subprocess
import tempfile
import time
import urllib.request

P=argparse.ArgumentParser(description=__doc__)
P.add_argument("cli",type=Path)
P.add_argument("--expected-cli-sha256",required=True)
args=P.parse_args()
CLI=args.cli.resolve(strict=True)
sha=lambda b:hashlib.sha256(b).hexdigest()
b64=lambda s:base64.b64encode(s.encode()).decode()
assert sha(CLI.read_bytes())==args.expected_cli_sha256
MAX=9223372036854775807
HERE=Path(__file__).resolve().parent
src=HERE.parent/"watch-worker-service"
schedule=(src/"schedule.loom").read_text()
worker=(src/"worker.loom").read_text()

def call(*args,error=None,cwd=None,raw=False):
    r=subprocess.run([CLI,*args],cwd=cwd,stdin=subprocess.DEVNULL,
                     stdout=subprocess.PIPE,stderr=subprocess.PIPE,timeout=40)
    if error:
        assert r.returncode and not r.stdout and json.loads(r.stderr)["code"]==error,(r.returncode,r.stdout,r.stderr,error)
        return None
    assert r.returncode==0 and not r.stderr,r.stderr
    return r.stdout if raw else json.loads(r.stdout)

with tempfile.TemporaryDirectory(prefix="atomloom-status-proof-") as tmp:
    root=Path(tmp)
    env={**os.environ,"HOME":str(root),"TMPDIR":str(root)}
    studio=subprocess.Popen([CLI,"studio","--addr","127.0.0.1:0"],cwd=root,env=env,stdin=subprocess.DEVNULL,
                            stdout=subprocess.PIPE,stderr=subprocess.PIPE,text=True)
    try:
        assert select.select([studio.stdout],[],[],8)[0]
        m=re.fullmatch(r"AtomLoom Studio: (http://127\.0\.0\.1:[0-9]+/)",studio.stdout.readline().strip())
        assert m
        origin=m[1].rstrip("/")
        opener=urllib.request.build_opener(urllib.request.ProxyHandler({}))
        def post(path,data):
            req=urllib.request.Request(origin+path,data=json.dumps(data).encode(),headers={"Content-Type":"application/json","Origin":origin,"Sec-Fetch-Site":"same-origin"})
            with opener.open(req,timeout=8)as r:
                return json.load(r)
        def review(source,sample):
            ins=post("/api/preview",{"formula":source,"inputs":"","execute":False,"contract":True})
            assert "outputs" not in ins
            ws=json.dumps({"format":"atomloom.studio.workspace","version":1,"formula":source,"inputs":sample})+"\n"
            return {"workspace_base64":b64(ws),"expected_workspace":sha(ws.encode()),"expected_plan":ins["hash"]}
        a=review(schedule,'{"state":{},"config":{},"tick":1,"scheduled_at":0}')
        b=review(worker,'{"n":0}')
        def prep(target):
            data=post("/api/authoring",{"action":"prepare_worker_service","schedule":a,"worker":b,"initial_base64":b64(json.dumps({"n":MAX})),"config_base64":b64("{}"),"settings":{"every_seconds":2,"max_slots":target,"worker_attempts":2,"node":"local-a"}})
            raw=data["package"].encode()
            pin=sha(raw)
            assert data["report"]["package_sha256"]==pin
            path=root/f"package-{target}.json"
            path.write_bytes(raw)
            return path,pin
        package,pin=prep(2)
        stale,stale_pin=prep(3)
    finally:
        studio.terminate()
        studio.communicate(timeout=8)

    def status(store,path=package,p=pin,error=None,raw=False):
        return call("watch-worker-service-status",path,"--expect-package",p,"--state-dir",store,error=error,raw=raw,cwd=root)
    def runargs(store):
        return ("watch-worker-service-package",package,"--expect-package",pin,"--state-dir",store)
    absent=root/"absent"
    status(absent,error="source_unavailable")
    assert not absent.exists()
    status(absent,p="0"*64,error="conflict")
    assert not absent.exists()
    malformed=root/"bad.json"
    malformed.write_bytes(package.read_bytes()+b" ")
    status(absent,path=malformed,p=sha(malformed.read_bytes()),error="invalid_input")
    assert not absent.exists()

    observed=None
    for n in range(5):
        store=root/f"held-{n}"
        proc=subprocess.Popen([CLI,*runargs(store)],cwd=root,stdin=subprocess.DEVNULL,stdout=subprocess.PIPE,
                              stderr=subprocess.PIPE,start_new_session=True)
        try:
            end=time.monotonic()+5
            while proc.poll() is None and time.monotonic()<end:
                try:
                    data=json.loads((store/"state.json").read_bytes())["Body"]["Data"]
                    pins=data["jobs/worker-service/v1"]["admissions"]
                    job=data["workerqueue/v1/job/"+pins[0]["pin"]["job"]]
                except (OSError,KeyError,IndexError,json.JSONDecodeError):
                    time.sleep(.001)
                    continue
                if len(pins)==1 and job["Status"]=="running":
                    os.killpg(proc.pid,signal.SIGSTOP)
                    raw=(store/"state.json").read_bytes()
                    d=json.loads(raw)["Body"]["Data"]
                    if d["workerqueue/v1/job/"+pins[0]["pin"]["job"]]["Status"]!="running":
                        os.killpg(proc.pid,signal.SIGCONT)
                        break
                    try:
                        first=status(store,raw=True)
                        r=json.loads(first)
                        assert r["observation"]=="committed_store_snapshot" and r["package_sha256"]==pin
                        assert r["ticks"]==r["admitted"]==r["worker_pending"]==1 and not r["target_settled"]
                        assert len(r["jobs"])==1 and r["jobs"][0]["status"]=="running" and r["jobs"][0]["attempt"]==1
                        j=r["jobs"][0]
                        assert j["deadline_kind"]=="lease_until" and j["deadline"] and j["result_receipt"] is None
                        assert status(store,raw=True)==first and (store/"state.json").read_bytes()==raw
                        observed=store
                    finally:
                        os.killpg(proc.pid,signal.SIGCONT)
                    break
                if job["Status"]=="succeeded":break
                time.sleep(.001)
            if observed:
                out,err=proc.communicate(timeout=30)
                assert proc.returncode==0 and not err,(proc.returncode,err)
                assert json.loads(out)["worker_succeeded"]==2
                break
        finally:
            if proc.poll() is None:
                os.killpg(proc.pid,signal.SIGKILL)
                proc.communicate(timeout=8)
    assert observed is not None,"running snapshot not observed; no lock-free proof"

    final=(observed/"state.json").read_bytes()
    report=status(observed,raw=True)
    r=json.loads(report)
    assert r["target_settled"] and r["ticks"]==r["max_slots"]==r["schedule_succeeded"]==r["admitted"]==r["worker_succeeded"]==2
    assert r["worker_pending"]==r["schedule_failed"]==r["worker_rejected"]==r["worker_canceled"]==0
    assert r["worker_output_ports"]=={"n":"int64"}
    assert isinstance(r["store_revision"],str) and len(r["jobs"])==2
    canonical=json.dumps({"n":MAX},sort_keys=True,separators=(",",":")).encode()
    for i,j in enumerate(r["jobs"],1):
        assert j["ordinal"]==i and j["tick"]==i and j["status"]=="succeeded" and j["attempt"]==1
        assert j["deadline_kind"]=="none" and j["deadline"] is None
        assert j["result_receipt"]=={"bytes":len(canonical),"sha256":sha(canonical)}
        output=call("queue-result-pinned","--dir",observed,"--job",j["job"],"--expect-plan",j["plan_sha256"],"--expect-task",j["task_sha256"])
        assert output["result"]=={"n":MAX}
    assert str(MAX).encode() not in report and status(observed,raw=True)==report
    assert call(*runargs(observed))["ticks"]==2 and status(observed,raw=True)==report
    status(observed,path=stale,p=stale_pin,error="conflict")
    assert (observed/"state.json").read_bytes()==final

    foreign=root/"foreign"
    initial=root/"initial.json"
    initial.write_text(json.dumps({"n":MAX}))
    sp=call("contract-text",src/"schedule.loom")["plan_hash"]
    call("watch",src/"schedule.loom","--state-dir",foreign,"--every","2s","--once","--initial",initial,"--expect-plan",sp)
    raw=(foreign/"state.json").read_bytes()
    status(foreign,error="conflict")
    assert (foreign/"state.json").read_bytes()==raw
    corrupt=root/"corrupt"
    shutil.copytree(observed,corrupt)
    raw=(corrupt/"state.json").read_bytes()
    broken=raw[:-1]+b"!"
    (corrupt/"state.json").write_bytes(broken)
    status(corrupt,error="conflict")
    assert (corrupt/"state.json").read_bytes()==broken
print("PASS actual stock read-only committed status with held running writer, stored lease, exact typed result SHA receipts, target replay, missing/wrong/stale/foreign/corrupt refusals without mutation")
