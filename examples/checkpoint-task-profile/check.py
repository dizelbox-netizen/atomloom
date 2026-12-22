#!/usr/bin/env python3
"""Independent task-pin and exact two-store FOLD/SCAN oracle."""
import fcntl
from hashlib import sha256
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory

binary = Path(sys.argv[1]).resolve(strict=True)
fixtures = Path(sys.argv[2]).resolve(strict=True) if len(sys.argv) == 3 else Path(__file__).resolve().parents[1]/"checkpoint-fold-scan"
SOURCE = (fixtures/"flow.loom").read_bytes()
PLAN = "6ad1bb4e39a21454c98a9a88eda0e3069bea30f505dc6ccdd15d4aa69b3707c8"
ID = "stocktake"
# Test-only constants, never use these as fresh nonces for a real logical run.
NONCE = "a"*64
LIMITS = dict(steps=18, bytes=8192, retries=1, timeout_ms=2000)
ROWS = [{"amount":2},{"amount":2},{"amount":-1}]


def run(*args, error=None):
    p=subprocess.run([binary,*args],stdin=subprocess.DEVNULL,capture_output=True,timeout=8)
    if error:
        assert p.returncode!=0 and not p.stdout and json.loads(p.stderr)["code"]==error
        assert NONCE.encode() not in p.stderr
        return None
    assert p.returncode==0 and not p.stderr,p.stderr
    assert NONCE.encode() not in p.stdout
    return json.loads(p.stdout)


def independent_task(initial, limits=LIMITS, nonce=NONCE):
    data = {"id":ID,"plan_sha256":PLAN,"input":{"initial":initial,"rows":ROWS},
            "limits":limits,"workers":1,"nonce":nonce}
    raw = json.dumps(data,separators=(",",":")).encode()
    return sha256(b"atomloom:prefix-task:v1"+bytes([0])+raw).hexdigest()


def expected(init):
    balance=init
    balances=[]
    for row in ROWS:
        balance+=row["amount"]
        balances.append(balance)
    return {"balance":balance,"balances":balances}


def snap(store):
    return {p.name:(p.read_bytes(),p.stat().st_mtime_ns) for p in store.iterdir()}


with TemporaryDirectory(prefix="prefix-task-logical-synthetic-") as d:
    root=Path(d)
    text=root/"flow.loom";text.write_bytes(SOURCE)
    portable=root/"flow.json"
    p=subprocess.run([binary,"compile-text",text],stdin=subprocess.DEVNULL,capture_output=True,timeout=8,check=True)
    portable.write_bytes(p.stdout)
    nonce=root/"nonce.txt";nonce.write_text(NONCE)
    opt=["--id",ID,"--expect-plan",PLAN]
    def admission(src,inp,limits=LIMITS):
        args=[src,*opt,"--input",inp,"--nonce-file",nonce,"--workers","1"]
        for k,v in limits.items():
            args+=["--"+k.replace("_","-"),str(v)]
        return args
    def chosen(store,pin):
        return ["--store",store,*opt,"--expect-task",pin]
    def status(pin,rev,done=False,completed=0):
        return dict(id=ID,plan_sha256=PLAN,revision=rev,completed=completed,total=2,done=done,task_sha256=pin)
    high,low=9223372036854775803,-9223372036854775808
    stores=[]
    for i,start in enumerate((high,low)):
        inp=root/f"input-{i}.json"
        inp.write_text(json.dumps({"rows":ROWS,"initial":start},indent=2))
        task=independent_task(start)
        store=root/f"state-{i}"
        stores.append((store,task,start))
        assert run("checkpoint-task-review",*admission(text,inp)) == status(task,0)
        assert run("checkpoint-task-review",*admission(portable,inp)) == status(task,0)
        assert not store.exists()
        altered={**LIMITS,"bytes":LIMITS["bytes"]+1}
        assert run("checkpoint-task-review",*admission(text,inp,altered))["task_sha256"]==independent_task(start,altered)
        run("checkpoint-task-start",*admission(text,inp,altered),"--store",store,"--expect-task",task,error="conflict")
        assert not store.exists()
        assert run("checkpoint-task-start",*admission(text,inp),"--store",store,"--expect-task",task)==status(task,1)
        run("checkpoint-task-result",*chosen(store,task),"--revision","1",error="source_unavailable")
        run("checkpoint-status","--store",store,"--id",ID,error="policy_denied")
        run("checkpoint-advance",text,"--store",store,*opt,"--revision","1",error="policy_denied")
        assert run("checkpoint-task-advance",text,*chosen(store,task),"--revision","1")==status(task,2,completed=1)
        inp.unlink()
    text.unlink()
    nonce.unlink()
    for i,(store,pin,init) in enumerate(stores):
        other=stores[1-i][1]
        frozen=snap(store)
        run("checkpoint-task-advance",portable,*chosen(store,other),"--revision","2",error="conflict")
        assert snap(store)==frozen
        assert run("checkpoint-task-advance",portable,*chosen(store,pin),"--revision","2")==status(pin,3,True,2)
        frozen=snap(store)
        with (store/"store.lock").open("rb") as fd:
            fcntl.flock(fd.fileno(),fcntl.LOCK_EX|fcntl.LOCK_NB)
            assert run("checkpoint-task-status",*chosen(store,pin))==status(pin,3,True,2)
            result=run("checkpoint-task-result",*chosen(store,pin),"--revision","3")
            assert result==dict(status(pin,3,True,2),result=expected(init))
            assert type(result["result"]["balance"]) is int
            run("checkpoint-task-result",*chosen(store,other),"--revision","3",error="conflict")
            run("checkpoint-task-result",*chosen(store,pin),"--revision","2",error="conflict")
            run("checkpoint-result-pinned","--store",store,*opt,"--expect-revision","3",error="policy_denied")
        assert snap(store)==frozen and NONCE.encode() not in (store/"state.json").read_bytes()
print("Pure task-bound FOLD/SCAN: independent canonical pins, correct restart, wrong-store and legacy refusal, exact final results.")
