import asyncio
from dataclasses import replace
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import AsyncMock, patch

from atomloom import AsyncEngine, Engine, EngineError, QueueCancellationReceipt, QueueSubmissionIdentity

ROOT = Path(__file__).resolve().parents[2]
BINARY = os.getenv("ATOMLOOM_TEST_BINARY")
SUPPORTED = sys.platform.startswith(("darwin", "linux", "freebsd"))
AT = "2026-12-20T00:00:01.000000001Z"
RUNNING = {"status": "running", "attempt": 1, "max_attempts": 2, "deadline": AT}


class QueueJobStatusTest(unittest.IsolatedAsyncioTestCase):
    async def test_timing_and_strict_boundary(self):
        e = AsyncEngine("unused")
        for as_of, timing in (
            ("2026-12-20T00:00:01Z", "lease_active"),
            ("2026-12-20T03:00:01.000000001+03:00", "lease_expired"),
        ):
            report = {**RUNNING, "timing": timing}
            with patch.object(e, "_local_command", new=AsyncMock(return_value=report)) as call:
                self.assertEqual(await e.queue_job_status("directory", "known", as_of=as_of), report)
                call.assert_awaited_once_with(["queue-job-status", "--dir", str(Path("directory").absolute()),
                                               "--job", "known", "--at", as_of], strict_json=True)
        with patch.object(e, "_local_command", new=AsyncMock(return_value={
            **RUNNING, "status": "retrying", "timing": "retry_due", "code": "temporary",
        })):
            self.assertEqual((await e.queue_job_status("directory", "known", as_of=AT))["timing"], "retry_due")

    def test_reject_private_fields_types_and_invalid_args(self):
        e = Engine("unused")
        for report in ({**RUNNING, "timing": "lease_active"}, {**RUNNING, "timing": "lease_expired", "token": "opaque"},
                       {**RUNNING, "attempt": True, "timing": "lease_expired"},
                       {**RUNNING, "deadline": AT[:-1] + "+00:00", "timing": "lease_expired"},
                       {**RUNNING, "status": "retrying", "timing": "retry_due", "code": "private"}):
            with patch.object(e, "_call", return_value=report):
                with self.assertRaisesRegex(EngineError, "invalid_engine_response"):
                    e.queue_job_status("directory", "known", as_of=AT)
        with patch.object(e, "_call") as call:
            for job, at in (("bad.job", AT), ("known", "0001-01-01T00:00:00Z"), ("known", "not a date")):
                with self.assertRaisesRegex(EngineError, "invalid_input"):
                    e.queue_job_status("directory", job, as_of=at)
            call.assert_not_called()

    async def test_child_failures_only_expose_expected_code(self):
        sync, async_engine = Engine("unused"), AsyncEngine("unused")
        for diagnostic, expected in (("private_secret_code", "invalid_engine_response"),
                                     ("source_unavailable", "source_unavailable")):
            failed = subprocess.CompletedProcess([], 1, b"", b'null')
            raw = json.dumps({"code": diagnostic, "stage": "secret-stage", "node": "secret-node"}).encode()
            failed.stderr = raw
            with patch("atomloom.subprocess.run", return_value=failed):
                with self.assertRaises(EngineError) as exc:
                    sync.queue_job_status("directory", "known")
            self.assertEqual(exc.exception.code, expected)
            self.assertNotIn("secret", str(exc.exception))
            self.assertTrue(exc.exception.__suppress_context__)
            with patch.object(async_engine, "_exchange", new=AsyncMock(return_value=(1, b"", raw))):
                with self.assertRaises(EngineError) as raised:
                    await async_engine.queue_job_status("directory", "known")
            self.assertEqual(raised.exception.code, expected)
            self.assertNotIn("secret", str(raised.exception))
            self.assertTrue(raised.exception.__suppress_context__)

    @unittest.skipUnless(BINARY and SUPPORTED, "requires explicit trusted Unix CLI")
    async def test_installed_native_read_only(self):
        binary = Path(BINARY).resolve(strict=True)
        sync, engine = Engine(binary), AsyncEngine(binary)
        name = "max-boundary"
        fixture = ROOT / "examples" / "queued-pure-flow" / "max-boundary.json"
        with tempfile.TemporaryDirectory() as work:
            directory = Path(work) / "new"
            with self.assertRaisesRegex(EngineError, "source_unavailable"):
                sync.queue_job_status(directory, name)
            self.assertFalse(directory.exists())
            def cli(*args):
                subprocess.run([binary, *args], check=True, capture_output=True, timeout=15)
            cli("queue-submit", "--dir", directory, "--job", fixture)
            state = directory / "state.json"
            for status, attempt in (("queued", 0), ("succeeded", 1)):
                if status == "succeeded":
                    cli("queue-run", "--dir", directory, "--node", "local-a", "--limit", "1")
                    self.assertEqual(sync.queue_result(directory, name)["result"]["result"], 9223372036854775807)
                before = state.read_bytes()
                expected = {"status": status, "attempt": attempt, "max_attempts": 2}
                self.assertEqual(sync.queue_job_status(directory, name), expected)
                self.assertEqual(await engine.queue_job_status(directory, name, as_of=AT), expected)
                self.assertEqual(state.read_bytes(), before)


class QueueControlTest(unittest.IsolatedAsyncioTestCase):
    plan, task = "1" * 64, "2" * 64
    identity = QueueSubmissionIdentity("known", 0, "queued", plan, task)

    async def test_fixed_commands_and_single_dispatch_on_lost_reply(self):
        sync, engine = Engine("unused"), AsyncEngine("unused")
        directory, source = str(Path("directory").absolute()), str(Path("job.json").absolute())
        receipt = {"job": "known", "attempt": 0, "status": "queued",
                   "plan_sha256": self.plan, "task_sha256": self.task}
        with patch.object(sync, "_call", return_value=receipt) as call:
            self.assertEqual(sync.queue_submit_with_identity("directory", "job.json"), self.identity)
            call.assert_called_once_with(
                ["queue-submit", "--dir", directory, "--job", source, "--include-identity"], strict_json=True,
            )
        argv = ["queue-cancel", "--dir", directory, "--job", "known", "--expect-plan",
                self.plan, "--expect-task", self.task, "--attempt", "1"]
        with patch.object(engine, "_local_command", side_effect=EngineError("deadline", node="private")) as call:
            with self.assertRaisesRegex(EngineError, "^AtomLoom: deadline$") as exc:
                await engine.queue_cancel_before_claim("directory", self.identity, attempt=1)
            self.assertEqual(exc.exception.node, "")
            call.assert_awaited_once_with(argv, strict_json=True)
        with patch.object(engine, "_local_command", side_effect=asyncio.CancelledError) as call:
            with self.assertRaises(asyncio.CancelledError):
                await engine.queue_cancel_before_claim("directory", self.identity, attempt=1)
            call.assert_awaited_once_with(argv, strict_json=True)
        with patch.object(sync, "_call", side_effect=EngineError("private-code", stage="private")) as call:
            with self.assertRaisesRegex(EngineError, "^AtomLoom: engine_failed$") as exc:
                sync.queue_cancel_before_claim("directory", self.identity, attempt=1)
            self.assertEqual(exc.exception.stage, "")
            call.assert_called_once_with(argv, strict_json=True)

    async def test_reject_untrusted_metadata_before_or_after_single_dispatch(self):
        sync, engine = Engine("unused"), AsyncEngine("unused")
        with patch.object(sync, "_call") as call, patch.object(engine, "_local_command") as async_call:
            for identity, attempt in ((self.identity, True), (self.identity, 16),
                                      (replace(self.identity, task_sha256="A" * 64), 0),
                                      (replace(self.identity, job="bad.job"), 0),
                                      (replace(self.identity, attempt=1), 0)):
                with self.assertRaisesRegex(EngineError, "invalid_input"):
                    sync.queue_cancel_before_claim("directory", identity, attempt=attempt)
                with self.assertRaisesRegex(EngineError, "invalid_input"):
                    await engine.queue_cancel_before_claim("directory", identity, attempt=attempt)
            with self.assertRaisesRegex(EngineError, "invalid_input"):
                await engine.queue_submit_with_identity("directory", "invalid\0path")
            call.assert_not_called()
            async_call.assert_not_awaited()
        receipt = {"job": "known", "attempt": 0, "status": "queued",
                   "plan_sha256": self.plan, "task_sha256": self.task}
        for bad in ({**receipt, "attempt": False}, {**receipt, "token": "private"},
                    {**receipt, "status": "running"}, {**receipt, "task_sha256": "short"}):
            with patch.object(sync, "_call", return_value=bad) as call:
                with self.assertRaisesRegex(EngineError, "invalid_engine_response"):
                    sync.queue_submit_with_identity("directory", "job.json")
                call.assert_called_once()
        receipt = {"job": "known", "attempt": 0, "status": "canceled", "code": "canceled"}
        for bad in ({**receipt, "attempt": False}, {**receipt, "task_sha256": self.task},
                    {**receipt, "job": "different"}, {**receipt, "attempt": 1},
                    {**receipt, "status": "stopped"}, {**receipt, "code": "private"}):
            with patch.object(engine, "_local_command", return_value=bad) as call:
                with self.assertRaisesRegex(EngineError, "invalid_engine_response"):
                    await engine.queue_cancel_before_claim("directory", self.identity, attempt=0)
                call.assert_awaited_once()

    @unittest.skipUnless(BINARY and SUPPORTED, "requires explicit trusted Unix CLI")
    async def test_installed_queue_submit_cancel_identity_and_stale_refusal(self):
        binary = Path(BINARY).resolve(strict=True)
        sync, engine = Engine(binary), AsyncEngine(binary)
        fixture = ROOT / "examples" / "queued-pure-flow" / "max-boundary.json"
        with tempfile.TemporaryDirectory() as work:
            base = Path(work)
            first, second, missing = base / "first", base / "second", base / "missing"
            a = sync.queue_submit_with_identity(first, fixture)
            raw = json.loads(fixture.read_bytes())
            raw["inputs"] = {key: value - 1 for key, value in raw["inputs"].items()}
            alt = base / "alt.json"
            alt.write_text(json.dumps(raw), encoding="utf-8")
            b = await engine.queue_submit_with_identity(second, alt)
            self.assertEqual((a.job, a.plan_sha256), (b.job, b.plan_sha256))
            self.assertNotEqual(a.task_sha256, b.task_sha256)
            snapshot = (first / "state.json").read_bytes()
            for identity, attempt in ((b, 0), (a, 1)):
                with self.assertRaisesRegex(EngineError, "^AtomLoom: conflict$"):
                    await engine.queue_cancel_before_claim(first, identity, attempt=attempt)
                self.assertEqual((first / "state.json").read_bytes(), snapshot)
            with self.assertRaisesRegex(EngineError, "^AtomLoom: source_unavailable$"):
                sync.queue_cancel_before_claim(missing, a, attempt=0)
            self.assertFalse(missing.exists())
            first_cancel = await engine.queue_cancel_before_claim(first, a, attempt=0)
            self.assertEqual(first_cancel, sync.queue_cancel_before_claim(second, b, attempt=0))
            self.assertEqual(first_cancel, QueueCancellationReceipt(a.job, 0, "canceled", "canceled"))
            snapshot = (first / "state.json").read_bytes()
            with self.assertRaisesRegex(EngineError, "^AtomLoom: conflict$"):
                sync.queue_cancel_before_claim(first, a, attempt=0)
            self.assertEqual(await engine.queue_job_status(first, a.job),
                             {"status": "canceled", "attempt": 0, "max_attempts": 2})
            with self.assertRaisesRegex(EngineError, "^AtomLoom: source_unavailable$"):
                sync.queue_result(first, a.job)
            self.assertEqual((first / "state.json").read_bytes(), snapshot)
