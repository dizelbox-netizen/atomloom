"""Owned stock CLI post-commit/pre-reply process-death witness (POSIX)."""
import hashlib
import json
import os
from pathlib import Path
import select
import signal
import subprocess
import sys
import tempfile
import time

PLAN = "6ad1bb4e39a21454c98a9a88eda0e3069bea30f505dc6ccdd15d4aa69b3707c8"
ID = "stocktake"
INITIAL = 9223372036854775803
# Test-only constants, never use these as fresh nonces for a real logical run.
NONCE = "a"*64
LIMITS = dict(steps=18, bytes=8192, retries=1, timeout_ms=2000)
ROWS = [{"amount":2},{"amount":2},{"amount":-1}]


BLOCK = b"~"
MAX_PIPE = 4 * 1024 * 1024

def eq(got, want, label):
    if got != want:
        raise AssertionError(f"{label}: {got!r} != {want!r}")

def independent_task(initial, limits=LIMITS, nonce=NONCE):
    data = {"id":ID,"plan_sha256":PLAN,"input":{"initial":initial,"rows":ROWS},
            "limits":limits,"workers":1,"nonce":nonce}
    raw = json.dumps(data,separators=(",",":")).encode()
    return hashlib.sha256(b"atomloom:prefix-task:v1"+bytes([0])+raw).hexdigest()


def run(cli, fixture, work):
    store = work / "store"
    state = store / "state.json"

    def invoke(*args):
        return subprocess.run([cli, *args], cwd=work, stdin=subprocess.DEVNULL,
                              capture_output=True, timeout=3)

    def success(r):
        eq((r.returncode,r.stderr),(0,b""),"success")
        return json.loads(r.stdout)

    def refusal(r, code):
        eq((r.returncode,r.stdout,json.loads(r.stderr)["code"]),(1,b"",code),"refusal")

    def snapshot():
        return state.read_bytes(), state.stat().st_mtime_ns

    source = work / "flow.loom"
    source.write_bytes(fixture.read_bytes())
    portable = work / "flow.json"
    portable.write_text(json.dumps(success(invoke("compile-text",source))))
    inputs = work / "inputs.json"
    inputs.write_text(json.dumps({"initial": INITIAL,"rows": ROWS}))
    nonce = work / "nonce.txt"
    nonce.write_text(NONCE)
    pin = independent_task(INITIAL)
    other = independent_task(INITIAL-1)
    opts = ["--id",ID,"--expect-plan",PLAN]

    def binding(task):
        return ["--store",store,*opts,"--expect-task",task]

    def status(revision):
        return dict(id=ID,plan_sha256=PLAN,task_sha256=pin,revision=revision,
                    completed=max(0,revision-1),total=2,done=revision==3)

    admission = [source,*opts,"--input",inputs,"--nonce-file",nonce,"--workers","1"]
    for key,value in LIMITS.items():
        admission += ["--"+key.replace("_","-"),str(value)]
    eq(success(invoke("checkpoint-task-review",*admission)),status(0),"review")
    eq(success(invoke("checkpoint-task-start",*admission,"--store",store,"--expect-task",pin)),
       status(1),"start")
    started = snapshot()
    dispatch = [cli,"checkpoint-task-advance",source,*binding(pin),"--revision","1"]
    rd,wr = os.pipe()
    proc = None
    try:
        os.set_blocking(wr,False)
        filled = 0
        pipe_buf = os.fpathconf(wr,"PC_PIPE_BUF")
        # For this one checkpoint, the compact stdout receipt emitted by Go Encoder
        # fits one atomic pipe write. Never free any space before reaping.
        one_receipt = status(2)
        if len(json.dumps(one_receipt)) + 64 >= pipe_buf:
            raise AssertionError("receipt not demonstrably smaller than PIPE_BUF")
        for chunk in (BLOCK*pipe_buf, BLOCK):
            while filled < MAX_PIPE:
                try:
                    filled += os.write(wr,chunk[:MAX_PIPE-filled])
                except BlockingIOError:
                    break
            else:
                raise AssertionError("cannot establish bounded full pipe")
        if filled < pipe_buf or select.select([], [wr], [], 0)[1]:
            raise AssertionError("pipe did not saturate")
        os.set_blocking(wr,True)
        with (work/"advance.stderr").open("w+b") as err:
            proc = subprocess.Popen(dispatch,cwd=work,stdin=subprocess.DEVNULL,
                                    stdout=wr,stderr=err,close_fds=True)
            deadline = time.monotonic() + 8
            while time.monotonic() < deadline:
                eq(proc.poll(),None,"owned advance alive before query")
                observed = success(invoke("checkpoint-task-status",*binding(pin)))
                if observed == status(2):
                    refusal(invoke("checkpoint-task-result",*binding(pin),"--revision","2"),
                            "source_unavailable")
                    break
                eq(observed,status(1),"waiting for first boundary")
                time.sleep(0.03)
            else:
                raise AssertionError("commit deadline")
            committed = snapshot()
            if committed[0] == started[0]:
                raise AssertionError("committed state bytes did not change")
            eq(proc.poll(),None,"owned advance alive before signal")
            proc.kill()
            eq(proc.wait(timeout=3),-signal.SIGKILL,"owned advance died by SIGKILL")
            err.seek(0)
            eq(err.read(),b"","advance stderr")
        os.close(wr)
        wr = None
        # Nonblocking: detection of a still-open output descriptor may never
        # hang this witness; the exact pipe content must end at sentinel EOF.
        os.set_blocking(rd,False)
        drained = bytearray()
        while True:
            chunk = os.read(rd, min(65536, MAX_PIPE + 1 - len(drained)))
            if not chunk:
                break
            drained.extend(chunk)
            if len(drained) > MAX_PIPE:
                raise AssertionError("pipe exceed scratch cap")
        eq(len(drained),filled,"no stdout bytes beyond prefill")
        if bytes(drained) != BLOCK * filled:
            raise AssertionError("unexpected advance stdout")
        eq(snapshot(), committed, "same state bytes and mtime after death")
    finally:
        try:
            if proc is not None and proc.poll() is None:
                proc.kill()
                proc.wait(timeout=3)
        finally:
            os.close(rd)
            if wr is not None:
                os.close(wr)
    eq(success(invoke("checkpoint-task-status",*binding(pin))),status(2),"fresh process boundary")
    refusal(invoke("checkpoint-task-result",*binding(pin),"--revision","2"),"source_unavailable")
    refusal(invoke("checkpoint-task-advance",portable,*binding(pin),"--revision","1"),"conflict")
    refusal(invoke("checkpoint-task-advance",portable,*binding(other),"--revision","2"),"conflict")
    eq(snapshot(),committed,"no changes on status, pending result or stale/wrong advance")
    for path in (source,inputs,nonce):
        path.unlink()
    eq(success(invoke("checkpoint-task-advance",portable,*binding(pin),"--revision","2")),
       status(3),"fresh continuation")
    final = snapshot()
    expected = dict(status(3),result={"balance":9223372036854775806,
                                    "balances":[9223372036854775805,9223372036854775807,
                                                9223372036854775806]})
    eq(success(invoke("checkpoint-task-result",*binding(pin),"--revision","3")),expected,
       "exact final result")
    refusal(invoke("checkpoint-task-advance",portable,*binding(pin),"--revision","2"),"conflict")
    refusal(invoke("checkpoint-task-result",*binding(other),"--revision","3"),"conflict")
    eq(success(invoke("checkpoint-task-status",*binding(pin))),status(3),"unchanged final revision")
    eq(snapshot(),final,"same final bytes and mtime")
    return {"committed_revision":2,"final_revision":3,"advance_stdout_bytes":len(drained)-filled,
            "pipe_bytes":filled,"pipe_buf":pipe_buf,"signal":signal.SIGKILL.name,
            "wrong_task":"conflict","stale_revision":"conflict","result":expected["result"]}


if __name__ == "__main__":
    if os.name != "posix" or len(sys.argv) not in (2,3) or not Path(sys.argv[1]).is_absolute():
        raise SystemExit("usage (POSIX): check.py /absolute/path/to/atomloom [flow.loom]")
    binary = Path(sys.argv[1]).resolve(strict=True)
    fixture = (Path(sys.argv[2]) if len(sys.argv)==3 else
               Path(__file__).resolve().parent.parent/"checkpoint-fold-scan"/"flow.loom").resolve(strict=True)
    with tempfile.TemporaryDirectory(prefix="prefix-task-commit-reply-") as directory:
        receipt = run(binary,fixture,Path(directory))
    print(json.dumps(receipt,separators=(",",":")))
