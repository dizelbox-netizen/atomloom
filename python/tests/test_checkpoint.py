import asyncio
import json
import os
from pathlib import Path
import sys
import tempfile
import unittest
from unittest.mock import patch

from atomloom import AsyncEngine, Engine, EngineError

BINARY = os.getenv("ATOMLOOM_TEST_BINARY")
PLAN = "ab" * 32
STATUS = {
    "id": "fixture", "plan_sha256": PLAN, "revision": 1, "completed": 0, "total": 2, "done": False,
}
LIMITS = {"steps": 8, "bytes": 4096, "retries": 2, "timeout_ms": 1000}


class CheckpointSDKTest(unittest.TestCase):
    def test_exact_argv_for_each_distinct_action(self):
        engine = Engine()
        store, formula, input_path = map(Path, ("--store-as-name", "two words", "inputs"))
        addr = ["--store", str(store.absolute()), "--id", "fixture"]
        with patch.object(engine, "_call", return_value=STATUS) as call:
            self.assertEqual(engine.checkpoint_start(
                store, "fixture", formula, input_path, expect_plan=PLAN, **LIMITS,
            ), STATUS)
            call.assert_called_once_with([
                "checkpoint-start", str(formula.absolute()), *addr, "--expect-plan", PLAN,
                "--input", str(input_path.absolute()), "--steps", "8", "--bytes", "4096",
                "--retries", "2", "--timeout-ms", "1000",
            ], strict_json=True)
        advanced = dict(STATUS, revision=2, completed=1)
        with patch.object(engine, "_call", return_value=advanced) as call:
            self.assertEqual(engine.checkpoint_advance(store, "fixture", formula, expect_plan=PLAN, revision=1), advanced)
            call.assert_called_once_with([
                "checkpoint-advance", str(formula.absolute()), *addr, "--expect-plan", PLAN,
                "--revision", "1",
            ], strict_json=True)
        with patch.object(engine, "_call", return_value=STATUS) as call:
            self.assertEqual(engine.checkpoint_status(store, "fixture"), STATUS)
            call.assert_called_once_with(["checkpoint-status", *addr], strict_json=True)
        value = {"n": 9223372036854775807}
        with patch.object(engine, "_call", return_value=value) as call:
            self.assertEqual(engine.checkpoint_result(store, "fixture"), value)
            call.assert_called_once_with(["checkpoint-result", *addr], strict_json=True)

    def test_worker_budget_is_optional_and_validated_before_spawn(self):
        engine = Engine()
        with patch.object(engine, "_call", return_value=STATUS) as call:
            def start(workers):
                engine.checkpoint_start("store", "fixture", "flow", "input", expect_plan=PLAN,
                                        workers=workers, **LIMITS)
                return call.call_args.args[0]

            default = start(None)
            self.assertNotIn("--workers", default)
            for workers in (1, 2, 128):
                self.assertEqual(start(workers), [*default, "--workers", str(workers)])
            call.reset_mock()
            for workers, code in ((0, "invalid_input"), (-1, "invalid_input"), (True, "invalid_input"),
                                  (2.0, "invalid_input"), ("2", "invalid_input"), (129, "limit")):
                with self.subTest(workers=workers), self.assertRaisesRegex(EngineError, code):
                    start(workers)
            call.assert_not_called()

    def test_exact_metadata_or_failure_and_local_preflight(self):
        engine = Engine()
        for bad in (
            dict(STATUS, values={"secret": 1}), dict(STATUS, id="other"), dict(STATUS, revision=True),
            dict(STATUS, done=0), dict(STATUS, total=129), dict(STATUS, completed=-1),
            dict(STATUS, done=True), dict(STATUS, revision=2), dict(STATUS, plan_sha256="A" * 64),
            dict(STATUS, completed=2, revision=3), dict(STATUS, completed=1, total=0),
        ):
            with patch.object(engine, "_call", return_value=bad):
                with self.assertRaisesRegex(EngineError, "invalid_engine_response"):
                    engine.checkpoint_status("state", "fixture")
        with patch.object(engine, "_call", return_value=dict(STATUS, plan_sha256="2" * 64)):
            with self.assertRaisesRegex(EngineError, "invalid_engine_response"):
                engine.checkpoint_start("store", "fixture", "formula", "input", expect_plan=PLAN, **LIMITS)
        with patch.object(engine, "_call", return_value=dict(STATUS, total=0, done=True, revision=2)):
            self.assertTrue(engine.checkpoint_advance("store", "fixture", "formula", expect_plan=PLAN, revision=1)["done"])
        with patch.object(engine, "_call", return_value=["not an object"]):
            with self.assertRaisesRegex(EngineError, "invalid_engine_response"):
                engine.checkpoint_result("state", "fixture")
        with patch.object(engine, "_call") as call:
            for revision, code in ((0, "invalid_input"), (True, "invalid_input"), (1 << 64, "limit")):
                with self.assertRaisesRegex(EngineError, code):
                    engine.checkpoint_advance("store", "fixture", "formula", expect_plan=PLAN, revision=revision)
            for changes, code in (({"bytes": 0}, "invalid_input"), ({"retries": 33}, "limit"),
                                  ({"steps": 2.0}, "invalid_input"), ({"timeout_ms": 30001}, "limit")):
                with self.assertRaisesRegex(EngineError, code):
                    engine.checkpoint_start("store", "fixture", "formula", "input",
                                            expect_plan=PLAN, **dict(LIMITS, **changes))
            with self.assertRaisesRegex(EngineError, "invalid_input"):
                engine.checkpoint_advance("store", "fixture", "formula", expect_plan="A" * 64, revision=1)
            for key in ("--option", "with spaces", "x" * 129):
                with self.assertRaisesRegex(EngineError, "invalid_input"):
                    engine.checkpoint_status("store", key)
            call.assert_not_called()

    @unittest.skipUnless(BINARY and sys.platform.startswith(("darwin", "linux", "freebsd")),
                         "Unix with a built AtomLoom CLI required")
    def test_native_checkpoint_survives_deleted_inputs(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            store, formula, drift, inputs = (root / n for n in ("store", "formula.json", "drift.json", "input.json"))
            doc = {
                "schema": 1, "name": "sdk-fixture", "inputs": {"n": "int64"},
                "steps": [{"id": name, "use": "integer.add@1.0.0",
                           "with": {"left": {"ref": ref}, "right": {"value": 1}}}
                          for name, ref in (("first", "inputs.n"), ("second", "steps.first"))],
                "outputs": {"n": {"ref": "steps.second"}},
            }
            formula.write_text(json.dumps(doc), encoding="utf-8")
            doc["steps"][1]["with"]["right"]["value"] = 0
            drift.write_text(json.dumps(doc), encoding="utf-8")
            inputs.write_text(json.dumps({"n": (1 << 63) - 3}), encoding="utf-8")
            e = Engine(BINARY)
            pin, drift_pin = e.validate(formula)["hash"], e.validate(drift)["hash"]
            with self.assertRaisesRegex(EngineError, "conflict"):
                e.checkpoint_start(store, "fixture", formula, inputs, expect_plan="0" * 64, **LIMITS)
            self.assertFalse(store.exists())
            initial = e.checkpoint_start(store, "fixture", formula, inputs, expect_plan=pin, **LIMITS)
            self.assertEqual(initial, dict(STATUS, plan_sha256=pin))
            first = e.checkpoint_advance(store, "fixture", formula, expect_plan=pin, revision=1)
            state = store / "state.json"
            before = state.read_bytes()
            inputs.unlink()
            # A fresh SDK object uses fresh native child processes and no input path.
            e = Engine(BINARY)
            self.assertEqual(e.checkpoint_status(store, "fixture"), first)
            with self.assertRaisesRegex(EngineError, "source_unavailable"):
                e.checkpoint_result(store, "fixture")
            for fp, chosen, revision, code in (
                (formula, "0" * 64, 2, "conflict"),
                (formula, pin, 1, "conflict"),
                (drift, drift_pin, 2, "invalid_version"),
            ):
                with self.assertRaisesRegex(EngineError, code):
                    e.checkpoint_advance(store, "fixture", fp, expect_plan=chosen, revision=revision)
            self.assertEqual(state.read_bytes(), before)
            final = e.checkpoint_advance(store, "fixture", formula, expect_plan=pin, revision=2)
            self.assertEqual(final, dict(first, revision=3, completed=2, done=True))
            before = state.read_bytes()
            self.assertEqual(e.checkpoint_result(store, "fixture"), {"n": (1 << 63) - 1})
            self.assertEqual(e.checkpoint_status(store, "fixture"), final)
            self.assertEqual(state.read_bytes(), before)


class AsyncCheckpointSDKTest(unittest.IsolatedAsyncioTestCase):
    async def test_async_worker_budget_only_on_start(self):
        client = AsyncEngine("unused")
        with patch.object(client, "_checkpoint_call", return_value=STATUS) as call:
            for workers, code in ((False, "invalid_input"), (0, "invalid_input"), (129, "limit")):
                with self.subTest(workers=workers), self.assertRaisesRegex(EngineError, code):
                    await client.checkpoint_start("store", "fixture", "flow", "input", expect_plan=PLAN,
                                                  workers=workers, **LIMITS)
            call.assert_not_awaited()
            await client.checkpoint_start("store", "fixture", "flow", "input", expect_plan=PLAN, **LIMITS)
            default = call.await_args.args[0]
            self.assertNotIn("--workers", default)
            await client.checkpoint_start("store", "fixture", "flow", "input", expect_plan=PLAN,
                                          workers=2, **LIMITS)
            self.assertEqual(call.await_args.args[0], [*default, "--workers", "2"])
            call.return_value = dict(STATUS, revision=2, completed=1)
            await client.checkpoint_advance("store", "fixture", "flow", expect_plan=PLAN, revision=1)
            self.assertNotIn("--workers", call.await_args.args[0])

    async def test_shared_preflight_and_strict_replies(self):
        client = AsyncEngine("unused")
        with patch.object(client, "_exchange") as child:
            with self.assertRaisesRegex(EngineError, "invalid_input"):
                await client.checkpoint_advance("store", "fixture", "formula", expect_plan=PLAN, revision=True)
            with self.assertRaisesRegex(EngineError, "limit"):
                await client.checkpoint_start("store", "fixture", "formula", "input",
                                              expect_plan=PLAN, **dict(LIMITS, steps=100001))
            child.assert_not_called()
            child.return_value = (0, json.dumps(dict(STATUS, plan_sha256="0"*64)).encode(), b"")
            with self.assertRaisesRegex(EngineError, "invalid_engine_response"):
                await client.checkpoint_start("store", "fixture", "formula", "input", expect_plan=PLAN, **LIMITS)
            for raw in (b'[]', b'{"n":0,"n":1}', b'{"n":9223372036854775808}', b'{"n":1.0}'):
                child.return_value = (0, raw, b"")
                with self.assertRaisesRegex(EngineError, "invalid_engine_response"):
                    await client.checkpoint_result("store", "fixture")
            child.side_effect = EngineError("conflict", stage="private", node="sensitive")
            with self.assertRaisesRegex(EngineError, "conflict") as err:
                await client.checkpoint_status("store", "fixture")
            self.assertEqual((err.exception.stage, err.exception.node), ("", ""))

    @unittest.skipUnless(BINARY and sys.platform.startswith(("darwin", "linux", "freebsd")), "local Unix CLI required")
    async def test_recover_after_commit_with_canceled_awaiter(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            store, formula, inputs = root / "store", root / "flow.loom", root / "input.json"
            source = """loom 1;
formula sdk-restart;
input n: int64;
let first = integer.add@1.0.0(left = $inputs.n, right = 1);
let second = integer.add@1.0.0(left = $steps.first, right = 1);
output n = $steps.second;
"""
            formula.write_text(source)
            inputs.write_text(json.dumps({"n": (1 << 63) - 3}))
            first = AsyncEngine(BINARY, parallelism=1)
            pin = (await first.compile_text(source))["plan_hash"]
            started = await first.checkpoint_start(store, "fixture", formula, inputs, expect_plan=pin, **LIMITS)
            self.assertEqual(started, dict(STATUS, plan_sha256=pin))
            with self.assertRaisesRegex(EngineError, "conflict"):
                await first.checkpoint_start(store, "fixture", formula, inputs, expect_plan=pin, **LIMITS)
            inputs.unlink()
            # Let the real child commit, then drop its reply before the caller sees it.
            committed = asyncio.Event()
            exchange = first._exchange

            async def drop_reply(*args):
                reply = await exchange(*args)
                if reply[0]:
                    return reply
                committed.set()
                await asyncio.Future()

            with patch.object(first, "_exchange", side_effect=drop_reply):
                task = asyncio.create_task(first.checkpoint_advance(
                    store, "fixture", formula, expect_plan=pin, revision=started["revision"]))
                try:
                    await asyncio.wait_for(committed.wait(), timeout=5)
                finally:
                    task.cancel()
                    with self.assertRaises(asyncio.CancelledError):
                        await task
            self.assertEqual((await first.checkpoint_status(store, "fixture"))["completed"], 1)
            next_client = AsyncEngine(BINARY)
            saved = await next_client.checkpoint_status(store, "fixture")
            self.assertEqual(saved, dict(started, revision=2, completed=1))
            with self.assertRaisesRegex(EngineError, "source_unavailable"):
                await next_client.checkpoint_result(store, "fixture")
            for revision, plan in ((1, pin), (2, "0"*64)):
                with self.assertRaisesRegex(EngineError, "conflict"):
                    await next_client.checkpoint_advance(store, "fixture", formula, revision=revision, expect_plan=plan)
            self.assertEqual(await next_client.checkpoint_status(store, "fixture"), saved)
            final = await next_client.checkpoint_advance(
                store, "fixture", formula, expect_plan=pin, revision=saved["revision"])
            self.assertEqual(final, dict(started, revision=3, completed=2, done=True))
            with self.assertRaisesRegex(EngineError, "conflict"):
                await next_client.checkpoint_advance(store, "fixture", formula, expect_plan=pin, revision=3)
            self.assertEqual(await AsyncEngine(BINARY).checkpoint_result(store, "fixture"), {"n": (1 << 63) - 1})
