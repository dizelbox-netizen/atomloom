import asyncio
from copy import deepcopy
from dataclasses import FrozenInstanceError
from hashlib import sha256
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import AsyncMock, patch

from atomloom import AsyncEngine, CheckpointTaskResult, CheckpointTaskStatus, Engine, EngineError

CLI = os.getenv("ATOMLOOM_TEST_BINARY")
ID, PLAN, TASK = "stocktake", "a"*64, "b"*64
VALUES = {"max": 9223372036854775807, "min": -9223372036854775808, "private": "not-in-repr"}
STATUS = {"id":ID,"plan_sha256":PLAN,"revision":2,"completed":1,"total":1,"done":True,"task_sha256":TASK}
FINAL = dict(STATUS, result=VALUES)
MATCH = dict(expect_plan=PLAN, expect_task=TASK)
PINNED = dict(MATCH, expect_revision=2)


class CheckpointTaskReadTest(unittest.TestCase):
    def test_exact_sync_cli_and_closed_metadata(self):
        engine=Engine("not-dispatched")
        with patch.object(engine,"_call",return_value=STATUS) as call:
            got=engine.checkpoint_task_status("store",ID,**MATCH)
            self.assertEqual(got,CheckpointTaskStatus(ID,PLAN,2,1,1,True,TASK))
            self.assertEqual(call.call_args.args[0],["checkpoint-task-status","--store",str(Path("store").absolute()),
                "--id",ID,"--expect-plan",PLAN,"--expect-task",TASK])
            self.assertTrue(call.call_args.kwargs["strict_json"])
            self.assertFalse(hasattr(got,"result"))
        data=deepcopy(FINAL)
        with patch.object(engine,"_call",return_value=data) as call:
            got=engine.checkpoint_task_result("store",ID,**PINNED)
            self.assertEqual(call.call_args.args[0][0],"checkpoint-task-result")
            self.assertEqual(call.call_args.args[0][-2:],["--revision","2"])
            self.assertEqual(got,CheckpointTaskResult(ID,PLAN,2,1,1,True,TASK,VALUES))
        data["result"]["private"]="changed"
        self.assertEqual(got.result["private"],"not-in-repr")
        self.assertNotIn("not-in-repr",repr(got))
        with self.assertRaises(FrozenInstanceError):
            got.task_sha256="changed"
        with patch.object(engine,"_call") as no:
            for options in (dict(PINNED,expect_task="bad"),dict(PINNED,expect_plan=PLAN.upper()),
                            dict(PINNED,expect_revision=0),dict(PINNED,expect_revision=True),
                            dict(PINNED,expect_revision=None)):
                with self.assertRaisesRegex(EngineError,"invalid_input"):
                    engine.checkpoint_task_result("store",ID,**options)
            with self.assertRaisesRegex(EngineError,"limit"):
                engine.checkpoint_task_result("store",ID,**dict(PINNED,expect_revision=1<<64))
            no.assert_not_called()

    def test_raw_response_and_errors_fail_closed(self):
        engine=Engine("not-dispatched")
        for bad in (dict(STATUS,result=VALUES),dict(STATUS,task_sha256="c"*64),dict(STATUS,revision=True),
                    dict(STATUS,total=129),dict(STATUS,nonce="private")):
            with patch.object(engine,"_call",return_value=bad):
                with self.assertRaisesRegex(EngineError,"invalid_engine_response"):
                    engine.checkpoint_task_status("store",ID,**MATCH)
        for bad in (dict(FINAL,result=[]),dict(FINAL,plan_sha256="c"*64),dict(FINAL,done=False),
                    dict(FINAL,revision=3,completed=2,total=2),dict(FINAL,id="other"),
                    dict(FINAL,result={"n":1<<63}),dict(FINAL,result={"n":1.0})):
            with patch.object(engine,"_call",return_value=bad):
                with self.assertRaisesRegex(EngineError,"invalid_engine_response"):
                    engine.checkpoint_task_result("store",ID,**PINNED)
        with patch.object(engine,"_call",side_effect=EngineError("private",stage="private",node="private")):
            with self.assertRaisesRegex(EngineError,"invalid_engine_response") as err:
                engine.checkpoint_task_status("store",ID,**MATCH)
        self.assertEqual((err.exception.stage,err.exception.node),("",""))
        self.assertIsNone(err.exception.__context__)
        self.assertIsNone(err.exception.__cause__)
        duplicate=json.dumps(STATUS).replace('"done":','"done":false,"done":').encode()
        with patch("atomloom.subprocess.run",return_value=subprocess.CompletedProcess([],0,duplicate,b"")):
            with self.assertRaisesRegex(EngineError,"invalid_engine_response"):
                engine.checkpoint_task_status("store",ID,**MATCH)

    def test_async_command_and_cancel_once(self):
        async def check():
            engine=AsyncEngine("not-dispatched")
            with patch.object(engine,"_local_command",new_callable=AsyncMock,return_value=STATUS) as runner:
                self.assertEqual((await engine.checkpoint_task_status("store",ID,**MATCH)).task_sha256,TASK)
                self.assertEqual(runner.await_args.args[0][0],"checkpoint-task-status")
                self.assertEqual(runner.await_args.kwargs,{"strict_json":True})
            with patch.object(engine,"_local_command",new_callable=AsyncMock,side_effect=asyncio.CancelledError) as runner:
                with self.assertRaises(asyncio.CancelledError):
                    await engine.checkpoint_task_result("store",ID,**PINNED)
                runner.assert_awaited_once()
        asyncio.run(check())

    @unittest.skipUnless(CLI and sys.platform in ("darwin","linux","freebsd"),"stock POSIX CLI required")
    def test_stock_two_stores_exact_fold_scan_and_readonly(self):
        import fcntl
        cli=Path(CLI).resolve(strict=True)
        e=Engine(cli)
        flow=Path(__file__).resolve().parents[2]/"examples/checkpoint-fold-scan/flow.loom"
        plan="6ad1bb4e39a21454c98a9a88eda0e3069bea30f505dc6ccdd15d4aa69b3707c8"
        limits=dict(steps=18,bytes=8192,retries=1,timeout_ms=2000)
        rows=[{"amount":2},{"amount":2},{"amount":-1}]
        args=["--id",ID,"--expect-plan",plan]
        def run(*argv):
            p=subprocess.run([cli,*argv],capture_output=True,stdin=subprocess.DEVNULL,timeout=10)
            self.assertEqual((p.returncode,p.stderr),(0,b""))
            return json.loads(p.stdout)
        with tempfile.TemporaryDirectory(prefix="sdk-task-two-stores-") as temp:
            scratch=Path(temp);nonce=scratch/"nonce.txt";nonce.write_text("a"*64)
            stores=[]
            for index,init in enumerate((9223372036854775803,-9223372036854775808)):
                inp=scratch/f"input-{index}.json";inp.write_text(json.dumps({"rows":rows,"initial":init}))
                store=scratch/f"state-{index}"
                content={"id":ID,"plan_sha256":plan,"input":{"initial":init,"rows":rows},
                         "limits":limits,"workers":1,"nonce":"a"*64}
                task=sha256(b"atomloom:prefix-task:v1"+bytes([0])+json.dumps(content,separators=(",",":")).encode()).hexdigest()
                opts=dict(expect_plan=plan,expect_task=task)
                add=["--input",inp,"--nonce-file",nonce,"--steps","18","--bytes","8192","--retries","1",
                     "--timeout-ms","2000","--workers","1"]
                matching=["--store",store,*args,"--expect-task",task]
                with self.assertRaisesRegex(EngineError,"source_unavailable"):
                    e.checkpoint_task_status(store,ID,**opts)
                self.assertFalse(store.exists())
                self.assertEqual(run("checkpoint-task-review",flow,*args,*add)["task_sha256"],task)
                run("checkpoint-task-start",flow,*matching,*add)
                start=e.checkpoint_task_status(store,ID,**opts)
                self.assertEqual(start,CheckpointTaskStatus(ID,plan,1,0,2,False,task))
                with self.assertRaisesRegex(EngineError,"source_unavailable"):
                    e.checkpoint_task_result(store,ID,expect_revision=1,**opts)
                for rev in (1,2):
                    run("checkpoint-task-advance",flow,*matching,"--revision",str(rev))
                stores.append((store,opts,init))
            for i,(store,opts,init) in enumerate(stores):
                def snapshot():
                    return {p.name:(p.read_bytes(),p.stat().st_mtime_ns) for p in store.iterdir()}
                before=snapshot()
                with (store/"store.lock").open("rb") as held:
                    fcntl.flock(held.fileno(),fcntl.LOCK_EX|fcntl.LOCK_NB)
                    got=e.checkpoint_task_result(store,ID,expect_revision=3,**opts)
                    self.assertEqual(got.result,{"balance":init+3,"balances":[init+2,init+4,init+3]})
                    async def read():
                        a=AsyncEngine(cli)
                        return (await a.checkpoint_task_status(store,ID,**opts),
                                await a.checkpoint_task_result(store,ID,expect_revision=3,**opts))
                    m,r=asyncio.run(read())
                    self.assertEqual(m,CheckpointTaskStatus(ID,plan,3,2,2,True,opts["expect_task"]))
                    self.assertEqual(r,got)
                    other=stores[1-i][1]
                    with self.assertRaisesRegex(EngineError,"conflict"):
                        e.checkpoint_task_status(store,ID,**other)
                    with self.assertRaisesRegex(EngineError,"conflict"):
                        e.checkpoint_task_result(store,ID,expect_revision=3,**other)
                    with self.assertRaisesRegex(EngineError,"conflict"):
                        e.checkpoint_task_result(store,ID,expect_revision=2,**opts)
                self.assertEqual(snapshot(),before)
