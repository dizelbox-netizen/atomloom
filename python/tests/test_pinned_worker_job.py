import asyncio
from hashlib import sha256
import json
import os
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest.mock import patch

from atomloom import AsyncEngine, Engine, EngineError

ROOT = Path(__file__).resolve().parents[2]
BINARY = os.getenv("ATOMLOOM_TEST_BINARY")
PLAN = "a" * 64
RAW = b'{ "id": "sample" }\r\n'
PIN = sha256(RAW).hexdigest()
REPORT = {"job": "sample", "sha256": PIN, "plan_sha256": PLAN, "outputs": {"n": 9223372036854775807}}
TRUSTED = {
    "max-boundary": (
        "c94389759000cdef4d24aaa6b790ebdc19834702757c127d9581a29b93f55ffc",
        "651d26a884c033f50eb4331788674c23c6b3a234d22b9a8d616c47b9f1ad9545", (1 << 63) - 1,
    ),
    "min-boundary": (
        "82444ba508441ddbfad27c962ca98c2e42adb4c73f54f1db62d21e52cd2f35f4",
        "9d3b48a24aa08f61653bd9f22c87ac022d0907475fd66dc3b2bcd37c85943544", -(1 << 63),
    ),
}


class PinnedWorkerJobSDKTest(unittest.TestCase):
    def test_native_argv_and_original_bytes(self):
        e = Engine("/through space/atomloom")
        simulated = subprocess.CompletedProcess([], 0, json.dumps(REPORT).encode(), b"")
        with patch("atomloom.subprocess.run", return_value=simulated) as call:
            self.assertEqual(e.run_pinned_worker_job(
                RAW, expected_job="sample", expected_sha256=PIN, expect_plan=PLAN,
            ), REPORT)
            call.assert_called_once_with([
                e.binary, "worker-run-job", "--sha256", PIN, "--expect-plan", PLAN,
            ], input=RAW, capture_output=True, timeout=e.timeout, check=False)

    def test_preflight_errors_never_run_child(self):
        e = Engine()
        over = b" " * ((512 << 10) + 4097)
        duplicate = b'{"id":"sample","id":"other"}'
        wrong_shape = b'["sample"]'
        for body, id, pin, plan, code in (
            (bytearray(RAW), "sample", PIN, PLAN, "invalid_input"),
            (over, "sample", PIN, PLAN, "limit"),
            (RAW, "--option", PIN, PLAN, "invalid_input"),
            (RAW, "sample", PIN, "A" * 64, "invalid_input"),
            (RAW, "sample", PIN + "\n", PLAN, "invalid_input"),
            (RAW + b" ", "sample", PIN, PLAN, "conflict"),
            (RAW, "different", PIN, PLAN, "conflict"),
            (duplicate, "sample", sha256(duplicate).hexdigest(), PLAN, "invalid_input"),
            (wrong_shape, "sample", sha256(wrong_shape).hexdigest(), PLAN, "invalid_input"),
        ):
            with self.subTest(code=code, id=id), patch("atomloom.subprocess.run") as call:
                with self.assertRaisesRegex(EngineError, code):
                    e.run_pinned_worker_job(body, expected_job=id, expected_sha256=pin, expect_plan=plan)
                call.assert_not_called()

    def test_strict_receipt_and_single_failed_attempt(self):
        e = Engine()
        for body in (
            json.dumps(dict(REPORT, job="another")).encode(),
            json.dumps(dict(REPORT, plan_sha256="1" * 64)).encode(),
            json.dumps(dict(REPORT, sha256=PLAN)).encode(),
            json.dumps(dict(REPORT, outputs=[])).encode(),
            json.dumps(dict(REPORT, duration=12)).encode(),
            json.dumps(dict(REPORT, outputs={"n": 1 << 63})).encode(),
            json.dumps(dict(REPORT, outputs={"n": 1.5})).encode(),
            json.dumps(REPORT).encode()[:-1] + b', "job":"sample"}',
        ):
            proc = subprocess.CompletedProcess([], 0, body, b"")
            with patch("atomloom.subprocess.run", return_value=proc) as call:
                with self.assertRaisesRegex(EngineError, "invalid_engine_response"):
                    e.run_pinned_worker_job(RAW, expected_job="sample", expected_sha256=PIN, expect_plan=PLAN)
                self.assertEqual(call.call_count, 1)
        error = subprocess.CompletedProcess([], 1, b"", b'{"code":"temporary","stage":"private","node":"private"}')
        with patch("atomloom.subprocess.run", return_value=error) as call:
            with self.assertRaises(EngineError) as caught:
                e.run_pinned_worker_job(RAW, expected_job="sample", expected_sha256=PIN, expect_plan=PLAN)
            self.assertEqual((caught.exception.code, caught.exception.stage, caught.exception.node),
                             ("temporary", "", ""))
            self.assertEqual(call.call_count, 1)

    def test_unknown_native_code_is_not_exposed(self):
        e = Engine()
        stderr = b'{"code":"private_marker","stage":"secret_stage","node":"secret_node","message":"secret_msg"}'
        error = subprocess.CompletedProcess([], 1, b"", stderr)
        with patch("atomloom.subprocess.run", return_value=error):
            with self.assertRaises(EngineError) as caught:
                e.run_pinned_worker_job(RAW, expected_job="sample", expected_sha256=PIN, expect_plan=PLAN)
        self.assertEqual((caught.exception.code, caught.exception.stage, caught.exception.node),
                         ("engine_failed", "", ""))
        self.assertNotIn("private_marker", str(caught.exception))

    @unittest.skipUnless(BINARY, "build the Go binary and set ATOMLOOM_TEST_BINARY")
    def test_stock_worker_exact_boundaries_and_no_files(self):
        e = Engine(Path(BINARY).resolve(strict=True))
        old = Path.cwd()
        with tempfile.TemporaryDirectory() as tmp:
            scratch = Path(tmp) / "Проверка"
            scratch.mkdir()
            os.chdir(scratch)
            try:
                for id, (job_pin, plan, exact) in TRUSTED.items():
                    job = (ROOT / "examples" / "queued-pure-flow" / f"{id}.json").read_bytes().replace(b"\r\n", b"\n")
                    self.assertEqual(sha256(job).hexdigest(), job_pin)
                    self.assertEqual(e.run_pinned_worker_job(
                        job, expected_job=id, expected_sha256=job_pin, expect_plan=plan,
                    ), {"job": id, "sha256": job_pin, "plan_sha256": plan, "outputs": {"result": exact}})
                    with self.assertRaisesRegex(EngineError, "conflict"):
                        e.run_pinned_worker_job(job, expected_job=id, expected_sha256=job_pin, expect_plan="0" * 64)
                    with self.assertRaisesRegex(EngineError, "conflict"):
                        e.run_pinned_worker_job(job + b" ", expected_job=id, expected_sha256=job_pin, expect_plan=plan)
                self.assertEqual(list(scratch.iterdir()), [])
            finally:
                os.chdir(old)


class AsyncPinnedWorkerJobSDKTest(unittest.IsolatedAsyncioTestCase):
    async def test_request_strict_receipt_sanitization_and_cancel(self):
        engine = AsyncEngine("atomloom")
        kwargs = dict(expected_job="sample", expected_sha256=PIN, expect_plan=PLAN)
        with patch.object(engine, "_local_command", return_value=REPORT) as command:
            for changed in (bytearray(RAW), RAW + b" "):
                with self.assertRaises(EngineError):
                    await engine.run_pinned_worker_job(changed, **kwargs)
            command.assert_not_called()
            self.assertEqual(await engine.run_pinned_worker_job(RAW, **kwargs), REPORT)
            command.assert_awaited_once_with(
                ["worker-run-job", "--sha256", PIN, "--expect-plan", PLAN],
                body=RAW, strict_json=True,
            )
        with patch.object(engine, "_local_command", return_value={**REPORT, "job": "unexpected"}) as command:
            with self.assertRaisesRegex(EngineError, "invalid_engine_response"):
                await engine.run_pinned_worker_job(RAW, **kwargs)
            self.assertEqual(command.await_count, 1)
        error = EngineError("temporary", stage="private", node="private")
        with patch.object(engine, "_local_command", side_effect=error) as command:
            with self.assertRaises(EngineError) as caught:
                await engine.run_pinned_worker_job(RAW, **kwargs)
            self.assertEqual((caught.exception.code, caught.exception.stage, caught.exception.node),
                             ("temporary", "", ""))
            self.assertEqual(command.await_count, 1)

        started = asyncio.Event()
        async def suspended(*args, **kwargs):
            started.set()
            await asyncio.Future()

        with patch.object(engine, "_local_command", side_effect=suspended) as command:
            task = asyncio.create_task(engine.run_pinned_worker_job(RAW, **kwargs))
            await asyncio.wait_for(started.wait(), 2)
            task.cancel()
            with self.assertRaises(asyncio.CancelledError):
                await task
            self.assertEqual(command.await_count, 1)

    async def test_unknown_native_code_is_not_exposed(self):
        e = AsyncEngine()
        stderr = b'{"code":"private_marker","stage":"secret_stage","node":"secret_node","message":"secret_msg"}'
        with patch.object(e, "_exchange", return_value=(1, b"", stderr)):
            with self.assertRaises(EngineError) as caught:
                await e.run_pinned_worker_job(RAW, expected_job="sample", expected_sha256=PIN, expect_plan=PLAN)
        self.assertEqual((caught.exception.code, caught.exception.stage, caught.exception.node),
                         ("engine_failed", "", ""))
        self.assertNotIn("private_marker", str(caught.exception))

    @unittest.skipUnless(BINARY, "build the Go binary and set ATOMLOOM_TEST_BINARY")
    async def test_stock_worker_concurrent_exact_sync_async_parity(self):
        path = Path(BINARY).resolve(strict=True)

        class ConcurrentNative(AsyncEngine):
            def __init__(self):
                super().__init__(path, parallelism=2)
                self.ready = asyncio.Event()
                self.native_requests = 0

            async def _exchange(self, argv, work, body=b""):
                self.native_requests += 1
                if self.native_requests == 2:
                    self.ready.set()
                await asyncio.wait_for(self.ready.wait(), 3)
                return await super()._exchange(argv, work, body)

        engine = ConcurrentNative()
        sync = Engine(path)
        calls = []
        for id, (pin, plan, exact) in TRUSTED.items():
            job = (ROOT / "examples" / "queued-pure-flow" / f"{id}.json").read_bytes().replace(b"\r\n", b"\n")
            self.assertEqual(sha256(job).hexdigest(), pin)
            expected = {"job": id, "sha256": pin, "plan_sha256": plan, "outputs": {"result": exact}}
            kwargs = dict(expected_job=id, expected_sha256=pin, expect_plan=plan)
            self.assertEqual(sync.run_pinned_worker_job(job, **kwargs), expected)
            calls.append((job, kwargs, expected))
        self.assertEqual(await asyncio.gather(*(engine.run_pinned_worker_job(job, **kw)
                                                for job, kw, _ in calls)), [expected for _, _, expected in calls])
        self.assertEqual(engine.native_requests, 2)
        job, kwargs, _ = calls[0]
        with self.assertRaisesRegex(EngineError, "conflict"):
            await engine.run_pinned_worker_job(job, **{**kwargs, "expect_plan": "0" * 64})
        self.assertEqual(engine.native_requests, 3)
