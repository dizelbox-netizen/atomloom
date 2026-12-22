import json
import os
from pathlib import Path
import sys
from tempfile import TemporaryDirectory
import unittest
from unittest.mock import AsyncMock, patch

from atomloom import AsyncEngine, Engine, EngineError

BIN = os.getenv("ATOMLOOM_TEST_BINARY")
UNIX = sys.platform.startswith(("darwin", "linux", "freebsd"))
PIN = "a" * 64
ROOT = Path("private store")
F = {"schema": 1, "name": "sdk_prefix", "inputs": {"n": "int64"}, "steps": [
    {"id": "a", "use": "integer.add@1.0.0", "with": {"left": {"ref": "inputs.n"}, "right": {"value": 1}}},
    {"id": "b", "use": "integer.add@1.0.0", "with": {"left": {"ref": "steps.a"}, "right": {"value": 1}}},
], "outputs": {"result": {"ref": "steps.b"}}}


def frame(revision, completed, **extra):
    return {"profile": "pure-prefix-v1", "protocol": 1, "request_id": "probe",
            "status": "waiting", "checkpoint": {"id": "fixture", "plan_sha256": PIN,
            "revision": revision, "completed": completed, "total": 2, "done": False}, **extra}


@unittest.skipUnless(UNIX, "prefix profile is only available with supported Unix stores")
class PrefixBridgeTest(unittest.IsolatedAsyncioTestCase):
    async def test_argv_and_strict_reply(self):
        e = AsyncEngine("unused")
        with patch.object(e, "_local_command", new=AsyncMock(return_value=frame(1, 0))) as cli:
            reply = await e.prefix_start(ROOT, "fixture", F, {"n": 9223372036854775805},
                                         expect_plan=PIN, request_id="probe")
            self.assertEqual(reply, frame(1, 0))
            argv = cli.await_args.args[0]
            self.assertEqual(argv, ["invoke-prefix", "--store", str(ROOT.absolute()), "--id", "fixture",
                                    "--expect-plan", PIN, "--expect-revision", "0"])
            self.assertEqual(json.loads(cli.await_args.kwargs["body"]), {
                "profile": "pure-prefix-v1", "protocol": 1, "request_id": "probe", "op": "start",
                "payload": {"formula": F, "inputs": {"n": 9223372036854775805}},
            })
        for corrupt in ({**frame(2, 1), "request_id": "other"},
                        {**frame(2, 1), "protocol": True}, frame(2, 1, outputs={}), frame(3, 2),
                        {**frame(2, 1), "checkpoint": {**frame(2, 1)["checkpoint"], "path": "sentinel"}}):
            with patch.object(e, "_local_command", new=AsyncMock(return_value=corrupt)):
                with self.assertRaisesRegex(EngineError, "invalid_engine_response"):
                    await e.prefix_resume(ROOT, "fixture", F, expect_plan=PIN, revision=1, request_id="probe")

    async def test_bad_local_arguments_and_sanitized_child(self):
        e = AsyncEngine("unused")
        with patch.object(e, "_local_command", new=AsyncMock()) as child:
            for revision in (True, 0, 129):
                with self.assertRaisesRegex(EngineError, "invalid_input"):
                    await e.prefix_resume(ROOT, "fixture", F, expect_plan=PIN, revision=revision)
            with self.assertRaisesRegex(EngineError, "limit"):
                await e.prefix_start(ROOT, "fixture", F, {"n": "x" * (256 << 10)}, expect_plan=PIN)
            with self.assertRaisesRegex(EngineError, "invalid_input"):
                await e.prefix_start(ROOT, "fixture", F, {"n": 1 << 63}, expect_plan=PIN)
            child.assert_not_called()
        for code, expected in (("bad_private_code", "invalid_engine_response"), ("conflict", "conflict")):
            with patch.object(e, "_local_command", new=AsyncMock(side_effect=EngineError(code, stage="private", node="sentinel"))):
                with self.assertRaises(EngineError) as raised:
                    await e.prefix_resume(ROOT, "fixture", F, expect_plan=PIN, revision=1)
                self.assertEqual(raised.exception.code, expected)
                self.assertNotIn("sentinel", str(raised.exception))
                self.assertTrue(raised.exception.__suppress_context__)
        with patch.object(e, "_local_command", new=AsyncMock(side_effect=EngineError("invalid_input"))):
            with self.assertRaisesRegex(EngineError, "invalid_version"):
                await e.prefix_capabilities()

    async def test_preflight_rejects_oversize_before_encoding(self):
        e = AsyncEngine("unused")
        cycle = []
        cycle.append(cycle)
        cases = [
            (F, {"n": "x" * (256 << 10)}, "limit"),
            (F, {"n": [0] * ((256 << 10) + 1)}, "limit"),
            (F, {"n": [9223372036854775807] * 15_000}, "limit"),
            (F, {"n": {"k" * (256 << 10): 0}}, "limit"),
            ({**F, "extra": ["x" * (160 << 10)] * 7}, {"n": 1}, "limit"),
            (F, {"n": cycle}, "invalid_input"),
        ]
        with patch.object(e, "_local_command", new=AsyncMock()) as child:
            with patch("atomloom._prefix._encode") as exact_encode:
                for formula, inputs, code in cases:
                    with self.subTest(code=code):
                        with self.assertRaisesRegex(EngineError, code):
                            await e.prefix_start(ROOT, "fixture", formula, inputs, expect_plan=PIN)
                exact_encode.assert_not_called()
            with self.assertRaisesRegex(EngineError, "limit"):
                # Character count below the cap; real UTF-8 bytes exceed it.
                await e.prefix_start(ROOT, "fixture", F, {"n": "🧪" * 70_000}, expect_plan=PIN)
            child.assert_not_called()

        inputs = {"n": 9223372036854775805, "note": "é"}
        with patch.object(e, "_local_command", new=AsyncMock(return_value=frame(1, 0))) as child:
            await e.prefix_start(ROOT, "fixture", F, inputs, expect_plan=PIN, request_id="probe")
            encoded = child.await_args.kwargs["body"]
            self.assertEqual(json.loads(encoded)["payload"]["inputs"], inputs)
            self.assertIn("é".encode(), encoded)

    async def test_queue_deadline_never_launches_or_mutates_store(self):
        e = AsyncEngine("unused", parallelism=1, queue_timeout=0.01)
        with TemporaryDirectory() as directory:
            store = Path(directory) / "private prefix"
            store.mkdir()
            state = store / "state.json"
            state.write_bytes(b"existing private checkpoint sentinel")
            await e._slots.acquire()
            try:
                with patch.object(e, "_exchange", new=AsyncMock()) as child:
                    with self.assertRaises(EngineError) as raised:
                        await e.prefix_resume(store, "fixture", F, expect_plan=PIN, revision=1)
                    child.assert_not_called()
                error = raised.exception
                self.assertEqual(error.code, "queue_deadline")
                self.assertEqual((error.stage, error.node), ("", ""))
                self.assertTrue(error.__suppress_context__)
                self.assertEqual(list(store.iterdir()), [state])
                self.assertEqual(state.read_bytes(), b"existing private checkpoint sentinel")
            finally:
                e._slots.release()

    @unittest.skipUnless(BIN, "requires pinned local stock CLI")
    async def test_installed_native_resume_exact(self):
        binary = Path(BIN).resolve(strict=True)
        e = AsyncEngine(binary)
        self.assertEqual((await e.prefix_capabilities())["operations"], ["start", "resume"])
        plan = Engine(binary).validate(F)["hash"]
        with TemporaryDirectory() as directory:
            store = Path(directory) / "private prefix"
            started = await e.prefix_start(store, "fixture", F, {"n": 9223372036854775805}, expect_plan=plan)
            self.assertEqual((started["status"], started["checkpoint"]["revision"]), ("waiting", 1))
            self.assertNotIn("outputs", started)
            waiting = await e.prefix_resume(store, "fixture", F, expect_plan=plan, revision=1)
            self.assertEqual((waiting["status"], waiting["checkpoint"]["revision"]), ("waiting", 2))
            before = (store / "state.json").read_bytes()
            with self.assertRaisesRegex(EngineError, "conflict"):
                await e.prefix_resume(store, "fixture", F, expect_plan=plan, revision=1)
            self.assertEqual((store / "state.json").read_bytes(), before)
            restored = await e.checkpoint_status(store, "fixture")
            self.assertEqual(restored, waiting["checkpoint"])
            done = await e.prefix_resume(store, "fixture", F, expect_plan=plan, revision=restored["revision"])
            self.assertEqual((done["status"], done["checkpoint"]["revision"]), ("completed", 3))
            self.assertEqual(done["outputs"], {"result": 9223372036854775807})
            self.assertIs(type(done["outputs"]["result"]), int)


class PrefixUnsupportedTest(unittest.IsolatedAsyncioTestCase):
    async def test_unsupported_os_never_spawns(self):
        e = AsyncEngine("unused")
        with patch("atomloom._prefix.sys.platform", "win32"), patch.object(e, "_local_command", new=AsyncMock()) as child:
            with self.assertRaisesRegex(EngineError, "source_unavailable"):
                await e.prefix_capabilities()
            with self.assertRaisesRegex(EngineError, "source_unavailable"):
                await e.prefix_start(ROOT, "fixture", F, {"n": 1}, expect_plan=PIN)
            child.assert_not_called()
