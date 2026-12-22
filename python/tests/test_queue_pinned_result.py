import asyncio
from copy import deepcopy
from dataclasses import FrozenInstanceError
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import AsyncMock, patch

from atomloom import AsyncEngine, Engine, EngineError, QueuePinnedResult
from atomloom._queue_pinned_result import queue_pinned_result

BINARY = os.getenv("ATOMLOOM_TEST_BINARY")
PLAN, TASK = "a"*64, "b"*64
JOB = "exact"
ALT = "d"*64
RESULT = {"max":9223372036854775807,"min":-9223372036854775808}
REPLY = {"job":JOB, "status":"succeeded", "attempt":1, "result":RESULT}


class QueuePinnedResultTest(unittest.TestCase):
    def test_strict_stable_wire_and_local_refusal(self):
        engine=Engine("unused")
        with patch.object(engine, "_call", return_value=deepcopy(REPLY)) as call:
            actual=engine.queue_result_pinned("store",JOB,expect_plan=PLAN,expect_task=TASK)
        self.assertEqual(actual,QueuePinnedResult(JOB,"succeeded",1,RESULT))
        self.assertEqual(call.call_args.args[0][0],"queue-result-pinned")
        self.assertEqual(call.call_args.args[0][3:],["--job",JOB,"--expect-plan",PLAN,"--expect-task",TASK])
        self.assertEqual(call.call_args.kwargs,{"strict_json":True})
        with self.assertRaises(FrozenInstanceError):
            actual.attempt=2
        with patch.object(engine,"_call") as no:
            for job,plan,task in (("../exact",PLAN,TASK),(JOB,PLAN.upper(),TASK),(JOB,PLAN,"bad")):
                with self.assertRaisesRegex(EngineError,"invalid_input"):
                    engine.queue_result_pinned("store",job,expect_plan=plan,expect_task=task)
            no.assert_not_called()
        async def wrapped():
            a=AsyncEngine("unused")
            with patch.object(a,"_local_command",new_callable=AsyncMock,return_value=deepcopy(REPLY)) as call:
                self.assertEqual(await a.queue_result_pinned("store",JOB,expect_plan=PLAN,expect_task=TASK),actual)
                self.assertEqual(call.await_args.kwargs,{"strict_json":True})
        asyncio.run(wrapped())

    def test_values_and_diagnostics_fail_closed(self):
        for malformed in (
            dict(REPLY,stale=True),dict(REPLY,job="other"),dict(REPLY,status="retrying"),
            dict(REPLY,attempt=True),dict(REPLY,attempt=17),dict(REPLY,result=[]),
            dict(REPLY,result={"n":9223372036854775808}),dict(REPLY,result={"n":1.0}),
            dict(REPLY,result={"s":"<"*(100<<10)}),dict(REPLY,result={"s":"\ud800"}),
        ):
            with self.assertRaisesRegex(EngineError,"invalid_engine_response"):
                queue_pinned_result(malformed,JOB)
        e=Engine("unused")
        nested=subprocess.CompletedProcess([],1,b"",b'['*1500+b'"local-only"'+b']'*1500)
        with patch("atomloom.subprocess.run",return_value=nested):
            with self.assertRaisesRegex(EngineError,"invalid_engine_response") as captured:
                e.queue_result_pinned("store",JOB,expect_plan=PLAN,expect_task=TASK)
            self.assertIsNone(captured.exception.__context__)
            self.assertIsNone(captured.exception.__cause__)
        async def refuse():
            a=AsyncEngine("unused")
            with patch.object(a,"_local_command",new_callable=AsyncMock, side_effect=EngineError("local-only")):
                with self.assertRaisesRegex(EngineError,"invalid_engine_response") as error:
                    await a.queue_result_pinned("store",JOB,expect_plan=PLAN,expect_task=TASK)
                self.assertIsNone(error.exception.__context__)
        asyncio.run(refuse())

    @unittest.skipUnless(BINARY and sys.platform in ("darwin","linux","freebsd"),"POSIX local stock CLI required")
    def test_stock_held_owner_lock_and_detached_exact_result(self):
        import fcntl

        cli=Path(BINARY).resolve()
        engine=Engine(cli)
        def run(*args, error=None):
            p=subprocess.run([cli,*args],timeout=12,capture_output=True,stdin=subprocess.DEVNULL)
            if error:
                self.assertEqual((p.returncode,p.stdout),(1,b""))
                self.assertEqual(json.loads(p.stderr)["code"],error)
                return None
            self.assertEqual((p.returncode,p.stderr),(0,b""))
            return json.loads(p.stdout)
        plan={"schema":1,"name":"synthetic_private_result","inputs":{"min":"int64","max":"int64"},"steps":[],
              "outputs":{"min":{"ref":"inputs.min"},"max":{"ref":"inputs.max"}}}
        with tempfile.TemporaryDirectory(prefix="atomloom-pinned-result-") as w:
            root=Path(w)
            queue=root/"queue"; job_file=root/"job.json"; other_file=root/"different.json"
            def doc(id, inputs, target=job_file):
                target.write_text(json.dumps({"schema":1,"id":id,"formula":plan,"inputs":inputs,"max_attempts":1}))
                return run("queue-check-job","--job",target)
            reviewed=doc(JOB,RESULT)
            alternate=doc(JOB,{**RESULT,"min":0},other_file)
            self.assertEqual(reviewed["plan_sha256"],alternate["plan_sha256"])
            self.assertNotEqual(reviewed["task_sha256"],alternate["task_sha256"])
            def args(id_,pins,store=queue):
                return ["--dir",store,"--job",id_,"--expect-plan",pins["plan_sha256"],"--expect-task",pins["task_sha256"]]
            def named(pins):
                return dict(expect_plan=pins["plan_sha256"],expect_task=pins["task_sha256"])
            run("queue-result-pinned",*args(JOB,reviewed),error="source_unavailable")
            self.assertFalse(queue.exists())
            run("queue-submit","--dir",queue,"--job",job_file)
            state=queue/"state.json"; lock=queue/"store.lock"
            def fingerprint():
                return {p.name:(p.stat().st_mtime_ns,p.read_bytes()) for p in queue.iterdir()}
            before=fingerprint()
            run("queue-result-pinned",*args(JOB,reviewed),error="temporary")
            run("queue-result-pinned",*args(JOB,alternate),error="conflict")
            self.assertEqual(fingerprint(),before)
            self.assertEqual(run("queue-run","--dir",queue,"--node","local-a","--limit","1")["processed"],1)
            canceled=doc("cancel-me",RESULT)
            run("queue-submit","--dir",queue,"--job",job_file)
            run("queue-cancel",*args("cancel-me",canceled),"--attempt","0")
            before=fingerprint()
            with lock.open("rb") as held:
                fcntl.flock(held.fileno(),fcntl.LOCK_EX|fcntl.LOCK_NB)
                self.assertEqual(run("queue-result-pinned",*args(JOB,reviewed)),REPLY)
                old=run("queue-result","--dir",queue,"--job",JOB)
                self.assertEqual(old,{"job":JOB,"status":"succeeded","result":RESULT})
                self.assertEqual(run("queue-match-job",*args(JOB,reviewed)),{"status":"succeeded","attempt":1})
                self.assertEqual(engine.queue_result_pinned(queue,JOB,**named(reviewed)),QueuePinnedResult(JOB,"succeeded",1,RESULT))
                actual=asyncio.run(AsyncEngine(cli).queue_result_pinned(queue,JOB,**named(reviewed)))
                self.assertEqual(actual.result,RESULT)
                with self.assertRaisesRegex(EngineError,"conflict"):
                    engine.queue_result_pinned(queue,JOB,**named(alternate))
                run("queue-result-pinned",*args("cancel-me",canceled),error="source_unavailable")
                run("queue-result-pinned",*args("absent",reviewed),error="source_unavailable")
                self.assertEqual(fingerprint(),before)
            state.write_bytes(b'{}')
            before=fingerprint()
            run("queue-result-pinned",*args(JOB,reviewed),error="conflict")
            self.assertEqual(fingerprint(),before)
