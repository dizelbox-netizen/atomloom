from dataclasses import FrozenInstanceError
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import AsyncMock, patch

from atomloom import (
    AsyncEngine, Engine, EngineError, QueueCheckedJobIdentity, QueueJobIdentityMatch,
)

BINARY = os.getenv("ATOMLOOM_TEST_BINARY")
SUPPORTED = sys.platform.startswith(("darwin", "linux", "freebsd"))
PLAN, TASK = "a" * 64, "b" * 64
CHECK = {"plan_sha256": PLAN, "task_sha256": TASK}


class QueueRecoveryTest(unittest.IsolatedAsyncioTestCase):
    async def test_detached_immutable_reports_and_exact_argv(self):
        sync, engine = Engine("stub"), AsyncEngine("stub")
        checking = ["queue-check-job", "--job", str(Path("input.json").absolute())]
        matching = ["queue-match-job", "--dir", str(Path("store").absolute()), "--job", "known",
                    "--expect-plan", PLAN, "--expect-task", TASK]
        with patch.object(sync, "_call", return_value=CHECK) as call:
            pinned = sync.queue_check_job("input.json")
            self.assertEqual(pinned, QueueCheckedJobIdentity(PLAN, TASK))
            with self.assertRaises(FrozenInstanceError):
                pinned.task_sha256 = "c" * 64
            call.assert_called_once_with(checking, strict_json=True)
        with patch.object(engine, "_local_command", new=AsyncMock(return_value=CHECK)) as call:
            self.assertEqual(await engine.queue_check_job("input.json"), pinned)
            call.assert_awaited_once_with(checking, strict_json=True)
        with patch.object(sync, "_call", return_value={"status": "queued", "attempt": 0}) as call:
            matched = sync.queue_match_job("store", "known", expect_plan=PLAN, expect_task=TASK)
            self.assertEqual(matched, QueueJobIdentityMatch("queued", 0))
            with self.assertRaises(FrozenInstanceError):
                matched.attempt = 2
            call.assert_called_once_with(matching, strict_json=True)
        with patch.object(engine, "_local_command", new=AsyncMock(return_value={"status": "rejected", "attempt": 0})) as call:
            # Catalog revalidation can reject a queued record before its first claim.
            self.assertEqual(await engine.queue_match_job("store", "known", expect_plan=PLAN, expect_task=TASK),
                             QueueJobIdentityMatch("rejected", 0))
            call.assert_awaited_once_with(matching, strict_json=True)

    async def test_strict_unknown_fields_status_types_and_no_dispatch_from_bad_input(self):
        sync, engine = Engine("stub"), AsyncEngine("stub")
        for bad in (None, {**CHECK, "inputs": {}}, {**CHECK, "plan_sha256": PLAN.upper()},
                    {"plan_sha256": PLAN}):
            with patch.object(sync, "_call", return_value=bad):
                with self.assertRaisesRegex(EngineError, "invalid_engine_response"):
                    sync.queue_check_job("input.json")
        for bad in ({"status": "queued", "attempt": True}, {"status": "queued", "attempt": 1},
                    {"status": "running", "attempt": 0}, {"status": "retrying", "attempt": 16},
                    {"status": "succeeded", "attempt": 17}, {"status": "run", "attempt": 1},
                    {"status": [], "attempt": 1}, {"status": "canceled", "attempt": 0, "task": TASK}):
            with patch.object(engine, "_local_command", new=AsyncMock(return_value=bad)):
                with self.assertRaisesRegex(EngineError, "invalid_engine_response"):
                    await engine.queue_match_job("store", "known", expect_plan=PLAN, expect_task=TASK)
        with patch.object(sync, "_call") as call:
            with self.assertRaisesRegex(EngineError, "invalid_input"):
                sync.queue_check_job("\0")
            for args in (("store","id.bad",PLAN,TASK), ("store","known",PLAN.upper(),TASK),
                         ("store","known",PLAN,"b"*63), ("\0","known",PLAN,TASK)):
                with self.assertRaisesRegex(EngineError, "invalid_input"):
                    sync.queue_match_job(args[0], args[1], expect_plan=args[2], expect_task=args[3])
            call.assert_not_called()
        with patch.object(engine, "_local_command", new=AsyncMock()) as call:
            with self.assertRaisesRegex(EngineError, "invalid_input"):
                await engine.queue_match_job("store", "known", expect_plan=PLAN, expect_task=False)
            call.assert_not_called()

    async def test_sanitized_native_failure_boundaries(self):
        sync, engine = Engine("stub"), AsyncEngine("stub")
        for value, expected in (("conflict", "conflict"), ("source_unavailable", "source_unavailable"),
                                ("private_debug", "engine_failed")):
            raw = EngineError(value)
            with patch.object(sync, "_call", side_effect=raw):
                with self.assertRaises(EngineError) as err:
                    sync.queue_check_job("job.json")
                self.assertEqual(err.exception.code,expected)
                self.assertTrue(err.exception.__suppress_context__)
            with patch.object(engine, "_local_command", new=AsyncMock(side_effect=raw)):
                with self.assertRaises(EngineError) as err:
                    await engine.queue_match_job("store", "known", expect_plan=PLAN, expect_task=TASK)
                self.assertEqual(err.exception.code,expected)
                self.assertTrue(err.exception.__suppress_context__)

    @unittest.skipUnless(BINARY and SUPPORTED, "requires explicit trusted Unix CLI")
    async def test_stock_cli_read_only_mismatch_and_unchanged_existing_queue(self):
        binary = Path(BINARY).resolve(strict=True)
        sync, engine = Engine(binary), AsyncEngine(binary)
        job = {"schema":1,"id":"exact","max_attempts":2,
               "formula":{"schema":1,"name":"proof","inputs":{"n":"int64"},
                          "steps":[{"id":"sum","use":"integer.add@1.0.0",
                                    "with":{"left":{"ref":"inputs.n"},"right":{"value":0}}}],
                          "outputs":{"value":{"ref":"steps.sum"}}},
               "inputs":{"n":9223372036854775807}}
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            store = root/"new-store"
            job_path, other_path = root/"job.json", root/"different.json"
            job_path.write_text(json.dumps(job),encoding="utf-8")
            other_path.write_text(json.dumps({**job,"inputs":{"n":0}}),encoding="utf-8")
            same = sync.queue_check_job(job_path)
            self.assertEqual(await engine.queue_check_job(job_path), same)
            other = await engine.queue_check_job(other_path)
            self.assertEqual(same.plan_sha256,other.plan_sha256)
            self.assertNotEqual(same.task_sha256,other.task_sha256)
            self.assertEqual(set(root.iterdir()),{job_path,other_path})
            def checked(identity):
                return {"expect_plan":identity.plan_sha256,"expect_task":identity.task_sha256}
            with self.assertRaisesRegex(EngineError, "source_unavailable"):
                await engine.queue_match_job(store,"exact",**checked(same))
            self.assertFalse(store.exists())
            def cli(*args):
                return subprocess.run([binary,*args],check=True,capture_output=True,timeout=15)
            cli("queue-submit","--dir",store,"--job",job_path)
            state = store/"state.json"
            for label, attempt in (("queued",0),("succeeded",1)):
                if attempt:
                    cli("queue-run","--dir",store,"--node","local-a","--limit","1")
                before = state.read_bytes()
                want = QueueJobIdentityMatch(label,attempt)
                self.assertEqual(sync.queue_match_job(store,"exact",**checked(same)),want)
                self.assertEqual(await engine.queue_match_job(store,"exact",**checked(same)),want)
                with self.assertRaisesRegex(EngineError, "conflict"):
                    await engine.queue_match_job(store,"exact",**checked(other))
                with self.assertRaisesRegex(EngineError, "source_unavailable"):
                    sync.queue_match_job(store,"absent",**checked(same))
                self.assertEqual(state.read_bytes(),before)


if __name__ == "__main__":
    unittest.main()
