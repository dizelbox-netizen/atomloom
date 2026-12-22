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

JOB = "synthetic_commit_witness"
STAGED = 9223372036854775776
ADD = 31
FLOW = b"""loom 1;
formula synthetic-commit-witness;
input value: int64;
let total = integer.add@1.0.0(left = $inputs.value, right = 31);
output total = $steps.total;
"""
BLOCK = b"~"
MAX_PIPE = 4 * 1024 * 1024

def eq(got, want, label):
    if got != want:
        raise AssertionError(f"{label}: {got!r} != {want!r}")

def run(cli, work):
    with cli.open("rb") as binary:
        digest = hashlib.sha256()
        for chunk in iter(lambda: binary.read(65536), b""):
            digest.update(chunk)
    cli_sha256 = digest.hexdigest()
    queue = work / "queue"
    state = queue / "state.json"
    def argv(command, *args):
        return [cli, command, "--dir", queue, *args]
    def invoke(args):
        return subprocess.run([cli, *args], cwd=work, stdin=subprocess.DEVNULL,
                              stdout=subprocess.PIPE, stderr=subprocess.PIPE, timeout=3)
    def success(r):
        eq((r.returncode, r.stderr), (0,b""), "success")
        return json.loads(r.stdout)
    def refusal(r, code):
        eq((r.returncode,r.stdout,json.loads(r.stderr)["code"]), (1,b"",code), "refusal")
    def snapshot():
        stat = state.stat()
        return state.read_bytes(), stat.st_mtime_ns
    flow_path = work / "flow.loom"
    flow_path.write_bytes(FLOW)
    formula = success(invoke(["compile-text",flow_path]))
    paths = []
    for index, n in enumerate((STAGED, STAGED - 1)):
        f = work / f"job{index}.json"
        f.write_text(json.dumps({"schema":1,"id":JOB,"formula":formula,
                                 "inputs":{"value":n},"max_attempts":2}))
        paths.append(f)
    ident, other = [success(invoke(["queue-check-job","--job", f])) for f in paths]
    eq(ident["plan_sha256"], other["plan_sha256"], "same reviewed plan")
    if ident["task_sha256"] == other["task_sha256"]:
        raise AssertionError("different inputs must yield distinct task digests")
    def pinned(bind):
        return argv("queue-result-pinned", "--job",JOB,"--expect-plan",bind["plan_sha256"],
                    "--expect-task",bind["task_sha256"])
    def qcall(command):
        return invoke(command[1:])
    def dispatch(node):
        return argv("queue-run","--node",node,"--limit","1")
    eq(success(qcall(argv("queue-submit","--job",paths[0],"--include-identity"))),
       {"job":JOB,"status":"queued","attempt":0,**ident}, "submitted")
    refusal(qcall(pinned(ident)), "temporary")
    queued = snapshot()
    expected = {"job":JOB,"status":"succeeded","attempt":1,"result":{"total":STAGED+ADD}}
    rd,wr = os.pipe()
    proc = None
    try:
        os.set_blocking(wr,False)
        filled = 0
        pipe_buf = os.fpathconf(wr,"PC_PIPE_BUF")
        # For this one job, the compact stdout receipt emitted by Go Encoder
        # fits one atomic pipe write. Never free any space before reaping.
        one_receipt = {"processed":1,"receipts":[{"job":JOB,"attempt":1,"status":"succeeded"}]}
        if len(json.dumps(one_receipt)) + 64 >= pipe_buf:
            raise AssertionError("receipt not demonstrably smaller than PIPE_BUF")
        for chunk in (BLOCK*pipe_buf, BLOCK):
            while filled < MAX_PIPE:
                try:
                    filled += os.write(wr,chunk)
                except BlockingIOError:
                    break
            else:
                raise AssertionError("cannot establish bounded full pipe")
        if filled < pipe_buf or select.select([], [wr], [], 0)[1]:
            raise AssertionError("pipe did not saturate")
        os.set_blocking(wr,True)
        with (work/"coordinator.stderr").open("w+b") as err:
            proc = subprocess.Popen(dispatch("local-a"),cwd=work,stdin=subprocess.DEVNULL,
                                    stdout=wr,stderr=err,close_fds=True)
            deadline = time.monotonic() + 8
            while time.monotonic() < deadline:
                eq(proc.poll(),None,"owned coordinator alive before query")
                r = qcall(pinned(ident))
                if r.returncode == 0:
                    eq(success(r),expected,"committed before death")
                    break
                refusal(r,"temporary")
                time.sleep(0.03)
            else:
                raise AssertionError("commit deadline")
            committed = snapshot()
            if committed[0] == queued[0]:
                raise AssertionError("terminal state bytes did not change")
            eq(proc.poll(),None,"owned coordinator alive before signal")
            proc.kill()
            eq(proc.wait(timeout=3),-signal.SIGKILL,"owned coordinator died by SIGKILL")
            err.seek(0)
            eq(err.read(),b"","coordinator stderr")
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
            raise AssertionError("unexpected coordinator stdout")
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
    eq(success(qcall(pinned(ident))), expected, "fresh process exact pinned result")
    eq(success(qcall(argv("queue-match-job","--job",JOB,"--expect-plan",ident["plan_sha256"],
                          "--expect-task",ident["task_sha256"]))),
       {"status":"succeeded","attempt":1}, "fresh independent identity")
    refusal(qcall(pinned(other)), "conflict")
    eq(success(qcall(dispatch("local-b"))), {"processed":0,"receipts":[]}, "no redispatch")
    eq(success(qcall(pinned(ident))), expected, "unchanged attempt after retry")
    eq(snapshot(), committed, "same state bytes and mtime after queries + retry")
    return {"cli_sha256":cli_sha256, **ident, "pipe_bytes":filled, "pipe_buf":pipe_buf,
            "coordinator_stdout_bytes":len(drained)-filled, "signal":signal.SIGKILL.name,
            "result":expected, "wrong_task":"conflict", "retry_processed":0,
            "committed_state_sha256":hashlib.sha256(committed[0]).hexdigest(),
            "state_bytes_and_mtime_unchanged":True}

if __name__ == "__main__":
    if os.name != "posix" or len(sys.argv) != 2 or not Path(sys.argv[1]).is_absolute():
        raise SystemExit("usage on POSIX: check.py /absolute/path/to/atomloom")
    cli = Path(sys.argv[1]).resolve(strict=True)
    if not cli.is_file() or not os.access(cli, os.X_OK):
        raise SystemExit("provide an executable AtomLoom binary")
    with tempfile.TemporaryDirectory(prefix="al-owned-worker-crash-") as work:
        print(json.dumps(run(cli, Path(work)), sort_keys=True))
