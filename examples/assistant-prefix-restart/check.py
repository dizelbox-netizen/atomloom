"""Prove local pure continuation across two independent Python host processes."""
import asyncio
import hashlib
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory

from atomloom import AsyncEngine, EngineError

HERE = Path(__file__).resolve().parent
FIXTURES = HERE.parent / "evaluated-worker-handoff"
PLAN = "11f90d463b86ee3e0b69e18cfa31fb762ba0fbae424ea056fbeb946a63550914"
SOURCE = "f0ff778bb5bb06c0820a588aee0652c5ea5deec1c13d8f16f2d34dd9b918df46"
JOB_FIXTURE = "88b0205d35cfa56015a6ca1fd0cde4e5962c81492ab24a01a356dfe63dbe8e2c"
NATIVE_REVIEW = "5969bb8c93ba3779e111c41fda46cb5513fa57b5523d236755c77dfd716c5639"
IDENTITY = "reviewed-new-open-items"
FIRST = {"id": IDENTITY, "plan_sha256": PLAN, "revision": 1, "completed": 0, "total": 4, "done": False}
RECOVERED = {**FIRST, "revision": 2, "completed": 1}


def digest(raw):
    return hashlib.sha256(raw).hexdigest()


def fixtures():
    raw_formula = (HERE.parent / "new-open-items" / "flow.loom.json").read_bytes()
    raw_job = (FIXTURES / "job.json").read_bytes()
    review_raw = (FIXTURES / "native-review.json").read_bytes()
    assert digest(review_raw) == NATIVE_REVIEW
    review = json.loads(review_raw)
    signoff = json.loads((FIXTURES / "synthetic-approval.json").read_bytes())
    assert digest(raw_formula) == review["candidate_sha256"] == SOURCE
    assert digest(raw_job) == signoff["job_fixture_sha256"] == JOB_FIXTURE
    assert review["plan_sha256"] == PLAN
    job = json.loads(raw_job)
    return json.loads(raw_formula), job


async def reject(call, code):
    try:
        await call
    except EngineError as exc:
        assert (exc.code, exc.stage, exc.node) == (code, "", "")
    else:
        raise AssertionError("expected the read or replay to be rejected")


async def host(binary, stage, store):
    formula, payload = fixtures()
    engine = AsyncEngine(binary)
    if stage == "start":
        assert await engine.prefix_capabilities() == {"profile": "pure-prefix-v1", "protocol": 1,
                                                       "operations": ["start", "resume"]}
        start = await engine.prefix_start(store, IDENTITY, formula, payload["input"], expect_plan=PLAN)
        assert start["status"] == "waiting" and start["checkpoint"] == FIRST and "outputs" not in start
        # Wait for the real child call to finish, but deliberately discard the
        # response. The fresh Python process gets no returned progress value.
        await engine.prefix_resume(store, IDENTITY, formula, expect_plan=PLAN, revision=FIRST["revision"])
        return

    state_path = store / "state.json"
    persisted = state_path.read_bytes()
    status = await engine.checkpoint_status(store, IDENTITY)
    assert status == RECOVERED
    await reject(engine.checkpoint_result(store, IDENTITY), "source_unavailable")
    await reject(engine.prefix_resume(store, IDENTITY, formula, expect_plan=PLAN, revision=1), "conflict")
    assert state_path.read_bytes() == persisted

    for completed in range(2, 5):
        reply = await engine.prefix_resume(store, IDENTITY, formula, expect_plan=PLAN, revision=status["revision"])
        status = reply["checkpoint"]
        done = completed == 4
        assert status == {**FIRST, "completed": completed, "revision": completed + 1, "done": done}
        if not done:
            assert reply["status"] == "waiting" and "outputs" not in reply
    assert reply["status"] == "completed" and reply["outputs"] == payload["expected"]
    assert [row["id"] for row in reply["outputs"]["items"]] == ["fresh", "restart"]
    assert [row["source_revision"] for row in reply["outputs"]["items"]] == [
        (1 << 63) - 1, (1 << 53) + 1,
    ]
    assert reply["outputs"]["count"] == 2
    terminal = state_path.read_bytes()
    assert await engine.checkpoint_status(store, IDENTITY) == status
    assert await engine.checkpoint_result(store, IDENTITY) == payload["expected"]
    await reject(engine.prefix_resume(store, IDENTITY, formula, expect_plan=PLAN, revision=status["revision"]),
                 "conflict")
    assert state_path.read_bytes() == terminal


def main():
    binary = Path(sys.argv[1]).resolve(strict=True)
    if len(sys.argv) == 4:
        asyncio.run(host(binary, sys.argv[2], Path(sys.argv[3])))
        return
    assert len(sys.argv) == 2
    if not sys.platform.startswith(("darwin", "linux", "freebsd")):
        print("SKIP: native pure prefix store is unavailable on this platform.")
        return
    with TemporaryDirectory(prefix="atomloom-assistant-prefix-restart-") as scratch:
        store = Path(scratch) / "owner private store"
        for stage in ("start", "recover"):
            child = subprocess.run(
                [sys.executable, "-I", "-B", Path(__file__).resolve(), binary, stage, store],
                stdin=subprocess.DEVNULL, capture_output=True, timeout=50,
            )
            assert child.returncode == 0 and child.stdout == child.stderr == b"", child.stderr.decode()
    print("Two Python hosts: discarded committed reply, recovered revision 2, exact two new-open items; no replay.")


if __name__ == "__main__":
    main()
