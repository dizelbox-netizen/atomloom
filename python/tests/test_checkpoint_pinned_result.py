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

from atomloom import AsyncEngine, CheckpointPinnedResult, Engine, EngineError
from atomloom._checkpoint_pinned_result import checkpoint_pinned_result

CLI = os.getenv("ATOMLOOM_TEST_BINARY")
PLAN = "a" * 64
ID = "exact"
VALUES = {"max": 9223372036854775807, "min": -9223372036854775808, "sensitive": "private-sentinel"}
REPLY = {"id": ID, "plan_sha256": PLAN, "revision": 2, "completed": 0, "total": 0, "done": True, "result": VALUES}


class CheckpointPinnedSDKTest(unittest.TestCase):
    def test_exact_arguments_bound_and_detached_receipt(self):
        engine = Engine("unused")
        owned = deepcopy(REPLY)
        options = dict(expect_plan=PLAN, expect_revision=2)
        with patch.object(engine, "_call", return_value=owned) as call:
            got = engine.checkpoint_result_pinned("store", ID, **options)
        self.assertEqual(got, CheckpointPinnedResult(ID, PLAN, 2, 0, 0, True, VALUES))
        self.assertNotIn("private-sentinel", repr(got))
        owned["result"]["sensitive"] = "changed"
        self.assertEqual(got.result["sensitive"], "private-sentinel")
        with self.assertRaises(FrozenInstanceError):
            got.revision = 5
        argv = call.call_args.args[0]
        self.assertEqual(argv, ["checkpoint-result-pinned", "--store", str(Path("store").absolute()),
                                "--id", ID, "--expect-plan", PLAN, "--expect-revision", "2"])
        self.assertTrue(call.call_args.kwargs["strict_json"])
        self.assertGreater(call.call_args.kwargs["stdout_limit"], 1 << 20)
        with patch.object(engine, "_call") as no:
            for id_, plan, revision, code in (
                ("../id", PLAN, 2, "invalid_input"), (ID, PLAN.upper(), 2, "invalid_input"),
                (ID, PLAN, True, "invalid_input"), (ID, PLAN, 0, "invalid_input"),
                (ID, PLAN, 1 << 64, "limit"), (ID, PLAN, "2", "invalid_input"),
            ):
                with self.assertRaisesRegex(EngineError, code):
                    engine.checkpoint_result_pinned("store", id_, expect_plan=plan, expect_revision=revision)
            no.assert_not_called()
        # Selectors permit full positive uint64; no successful native receipt
        # can have a revision larger than the checkpoint's bounded step count.
        with patch.object(engine, "_call", side_effect=EngineError("conflict")) as same:
            with self.assertRaisesRegex(EngineError, "conflict"):
                engine.checkpoint_result_pinned("store", ID, expect_plan=PLAN, expect_revision=(1 << 64)-1)
            self.assertEqual(same.call_args.args[0][-1], "18446744073709551615")

    def test_bad_wire_and_exception_redaction(self):
        for raw in (
            dict(REPLY, id="other"), dict(REPLY, plan_sha256="b"*64), dict(REPLY, done=False),
            dict(REPLY, revision=True), dict(REPLY, revision=3), dict(REPLY, completed=1),
            dict(REPLY, total=129), dict(REPLY, extra="private-sentinel"), dict(REPLY, result=[]),
            dict(REPLY, result={"n":1.0}), dict(REPLY, result={"n":1<<63}),
            dict(REPLY, result={"s":"<"*(220<<10)}), dict(REPLY, result={"s":"\ud800"}),
        ):
            with self.assertRaisesRegex(EngineError, "invalid_engine_response"):
                checkpoint_pinned_result(raw, ID, PLAN, 2)
        engine=Engine("unused")
        with patch.object(engine,"_call",side_effect=EngineError("private-sentinel",stage="hidden",node="private-file")):
            with self.assertRaisesRegex(EngineError,"invalid_engine_response") as error:
                engine.checkpoint_result_pinned("store",ID,expect_plan=PLAN,expect_revision=2)
        self.assertIsNone(error.exception.__context__)
        self.assertIsNone(error.exception.__cause__)
        self.assertEqual((error.exception.stage,error.exception.node),("",""))

    def test_async_wire_and_cancellation(self):
        async def exercise():
            engine=AsyncEngine("unused")
            with patch.object(engine,"_local_command",new_callable=AsyncMock,return_value=deepcopy(REPLY)) as call:
                got=await engine.checkpoint_result_pinned("store",ID,expect_plan=PLAN,expect_revision=2)
                self.assertEqual(got.result,VALUES)
                self.assertEqual(call.await_args.kwargs,{"strict_json":True})
            with patch.object(engine,"_local_command",new_callable=AsyncMock,side_effect=asyncio.CancelledError) as call:
                with self.assertRaises(asyncio.CancelledError):
                    await engine.checkpoint_result_pinned("store",ID,expect_plan=PLAN,expect_revision=2)
                call.assert_awaited_once()
        asyncio.run(exercise())

    @unittest.skipUnless(CLI and sys.platform in ("darwin","linux","freebsd"),"stock POSIX checkpoint CLI required")
    def test_stock_exact_result_and_held_writer_no_changes(self):
        import fcntl
        cli=Path(CLI).resolve(strict=True)
        engine=Engine(cli)
        with tempfile.TemporaryDirectory(prefix="sdk-checkpoint-proof-") as temp:
            root=Path(temp); store=root/"store"; flow=root/"flow.loom"; inp=root/"input.json"
            flow.write_text("loom 1; formula result; input max:int64; input min:int64; input sensitive:string;"
                            "output max=$inputs.max; output min=$inputs.min; output sensitive=$inputs.sensitive;")
            inp.write_text(json.dumps(VALUES))
            raw=subprocess.run([cli,"contract-text",flow],capture_output=True,check=True,timeout=7)
            plan=json.loads(raw.stdout)["plan_hash"]
            def pinned(revision, selected=plan):
                return engine.checkpoint_result_pinned(store,ID,expect_plan=selected,expect_revision=revision)
            with self.assertRaisesRegex(EngineError,"source_unavailable"):
                pinned(1)
            self.assertFalse(store.exists())
            start=engine.checkpoint_start(store,ID,flow,inp,expect_plan=plan,steps=4,bytes=4096,retries=1,timeout_ms=2000)
            self.assertEqual(start["revision"],1)
            with self.assertRaisesRegex(EngineError,"source_unavailable"):
                pinned(1)
            done=engine.checkpoint_advance(store,ID,flow,expect_plan=plan,revision=1)
            self.assertEqual(done["revision"],2)
            def fingerprint():
                return {p.name:(p.stat().st_mtime_ns,p.read_bytes()) for p in store.iterdir()}
            before=fingerprint()
            with (store/"store.lock").open("rb") as lock:
                fcntl.flock(lock.fileno(),fcntl.LOCK_EX|fcntl.LOCK_NB)
                self.assertEqual(pinned(2),CheckpointPinnedResult(ID,plan,2,0,0,True,VALUES))
                async_result=asyncio.run(AsyncEngine(cli).checkpoint_result_pinned(store,ID,expect_plan=plan,expect_revision=2))
                self.assertEqual(async_result.result,VALUES)
                with self.assertRaisesRegex(EngineError,"conflict"):
                    pinned(2,"0"*64)
                with self.assertRaisesRegex(EngineError,"conflict"):
                    pinned(1)
                self.assertEqual(engine.checkpoint_result(store,ID),VALUES)
            self.assertEqual(fingerprint(),before)
