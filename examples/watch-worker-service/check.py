"""Verify the real bounded service using only disposable private stores."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import signal
import subprocess
import tempfile
import time

HERE = Path(__file__).resolve().parent
MAX = 9223372036854775807
PARSER = argparse.ArgumentParser(description=__doc__)
PARSER.add_argument("cli", type=Path)
PARSER.add_argument("--expected-cli-sha256", required=True)
ARGS = PARSER.parse_args()
CLI = ARGS.cli.resolve(strict=True)
assert hashlib.sha256(CLI.read_bytes()).hexdigest() == ARGS.expected_cli_sha256

def call(*args, error=None, timeout=45):
    r = subprocess.run([CLI, *args], stdin=subprocess.DEVNULL,
                       stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                       timeout=timeout)
    if error:
        assert r.returncode != 0 and not r.stdout, r
        assert json.loads(r.stderr)["code"] == error, r.stderr
        return None
    assert r.returncode == 0 and not r.stderr, (r.returncode, r.stderr)
    return json.loads(r.stdout)

def state(store):
    raw = (store / "state.json").read_bytes()
    env = json.loads(raw)
    return raw, env["Body"]["Data"]

def marker(data):
    return data["jobs/worker-service/v1"]

def own_jobs(data):
    pins = [a["pin"] for a in marker(data)["admissions"]]
    return [(p, data["workerqueue/v1/job/" + p["job"]]) for p in pins]

def verify(store, report, want_first_attempt=None):
    assert report == {"reason":"target_reached","max_slots":2,"ticks":2,
                      "schedule_succeeded":2,"schedule_failed":0,"admitted":2,
                      "worker_succeeded":2,"worker_rejected":0,"worker_canceled":0}, report
    raw,data=state(store)
    assert len(marker(data)["admissions"])==2
    jobs=own_jobs(data)
    assert len({p["job"] for p,_ in jobs})==2
    for i,(p,j) in enumerate(jobs):
        assert j["Status"]=="succeeded"
        result=call("queue-result-pinned","--dir",store,"--job",p["job"],
                    "--expect-plan",p["plan_sha256"],"--expect-task",p["task_sha256"])
        assert result["result"]=={"n":MAX} and result["status"]=="succeeded"
        if i==0 and want_first_attempt is not None:
            assert result["attempt"]==want_first_attempt
        if i==1:
            assert result["attempt"]==1
    assert (store/"state.json").read_bytes()==raw
    return raw

def owned_start(args):
    return subprocess.Popen([CLI,*args],stdin=subprocess.DEVNULL,stdout=subprocess.PIPE,
                            stderr=subprocess.PIPE,start_new_session=True)

def group_stop(p,sig):
    if p.poll() is None:
        os.killpg(p.pid,sig)
    return p.communicate(timeout=8)

with tempfile.TemporaryDirectory(prefix="atomloom-service-proof-") as tmp:
    root=Path(tmp)
    schedule=HERE/"schedule.loom"
    worker=HERE/"worker.loom"
    compiled=root/"worker.json"
    compiled.write_text(json.dumps(call("compile-text",worker)))
    initial=root/"initial.json"; initial.write_text(json.dumps({"n":MAX}))
    config=root/"config.json"; config.write_text("{}")
    altered=root/"altered.json"; altered.write_text('{"other":1}')
    sp=call("contract-text",schedule)["plan_hash"]
    wp=call("contract-text",worker)["plan_hash"]
    normal=root/"normal"
    def argv(store,*,target="2",conf=config,worker_pin=wp,every="2s"):
        return ("watch-worker-service",schedule,"--state-dir",store,"--every",every,
                "--initial",initial,"--config",conf,"--expect-plan",sp,"--enqueue-worker",compiled,
                "--expect-worker-plan",worker_pin,"--worker-attempts","2",
                "--node","local-a","--max-slots",target)
    call(*argv(normal,worker_pin="0"*64),error="invalid_version")
    assert not normal.exists()
    report=call(*argv(normal))
    before=verify(normal,report,1)
    assert call(*argv(normal))==report and (normal/"state.json").read_bytes()==before
    for other in (argv(normal,target="3"),argv(normal,conf=altered),argv(normal,every="3s")):
        call(*other,error="conflict")
        assert (normal/"state.json").read_bytes()==before

    # Observe an actual committed claim while the stock foreground process
    # is alive, then kill only that owned process group. The first claim is
    # no longer usable; recovery waits for the real lease and recomputes.
    crashed=None
    for attempt in range(5):
        store=root/f"crash-{attempt}"
        p=owned_start(argv(store,every="3s"))
        try:
            deadline=time.monotonic()+5
            while p.poll() is None and time.monotonic()<deadline:
                try:
                    _,data=state(store)
                    jobs=own_jobs(data)
                except (OSError,KeyError,json.JSONDecodeError):
                    time.sleep(.001)
                    continue
                if len(jobs)==1 and jobs[0][1]["Status"]=="running":
                    os.killpg(p.pid,signal.SIGSTOP)
                    _,stopped=state(store)
                    current=own_jobs(stopped)
                    if len(current)==1 and current[0][1]["Status"]=="running":
                        crashed=store
                        first=current[0][0]
                        out,err=group_stop(p,signal.SIGKILL)
                        assert p.returncode<0 and not out, (p.returncode,out,err)
                        break
                    os.killpg(p.pid,signal.SIGCONT)
                if jobs and jobs[0][1]["Status"]=="succeeded":break
                time.sleep(.001)
        finally:
            if p.poll() is None:
                group_stop(p,signal.SIGKILL)
        if crashed:break
    assert crashed is not None, "could not observe running claim before reply; no crash proof"
    pre,data=state(crashed)
    assert own_jobs(data)[0][0]==first and own_jobs(data)[0][1]["Attempt"]==1
    call(*argv(crashed,every="3s",target="3"),error="conflict")
    assert (crashed/"state.json").read_bytes()==pre
    report=call(*argv(crashed,every="3s"))
    final=verify(crashed,report,2)
    assert call(*argv(crashed,every="3s"))==report
    assert (crashed/"state.json").read_bytes()==final
    # Graceful cancel while waiting for a later slot, not an invented result.
    canceled=root/"canceled"
    p=owned_start(argv(canceled,every="8s"))
    try:
        end=time.monotonic()+5
        while time.monotonic()<end and p.poll() is None:
            try:
                _,data=state(canceled)
                if len(own_jobs(data))==1 and own_jobs(data)[0][1]["Status"]=="succeeded":
                    break
            except (OSError,KeyError,json.JSONDecodeError):
                pass
            time.sleep(.01)
        else:
            raise AssertionError("no first completed slot observed")
        out,err=group_stop(p,signal.SIGTERM)
        assert p.returncode!=0 and not out and json.loads(err)["code"]=="canceled"
    finally:
        if p.poll() is None:group_stop(p,signal.SIGKILL)
    _,data=state(canceled)
    assert len(own_jobs(data))==1
    report=call(*argv(canceled,every="8s"))
    verify(canceled,report,1)
print("PASS actual stock CLI: exact MaxInt64 twice, absolute replay, pin/config/target refusals, observed claim process-group crash and attempt-two recovery, graceful cancellation/reopen")
