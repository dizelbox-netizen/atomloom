import asyncio
from unittest import TestCase
from unittest.mock import AsyncMock, patch

from atomloom import AsyncEngine, Engine, EngineError

PIN = "a" * 64
TEXT = "loom 1;\r\n# synthetic\r\n"
INPUT = {"n": -(1 << 63)}
OUTPUT = {"n": (1 << 63) - 1}
COMPILED = {"plan_hash": PIN, "contract": {"plan_hash": PIN},
            "formula": {"schema": 1, "entry": {}, "definitions": {}}}
REPLY = {"protocol": 1, "request_id": "toy", "state": "completed",
         "plan_hash": PIN, "outputs": OUTPUT}


class AuthoredTextWrappers(TestCase):
    def test_sync_explicit_text_and_native_plan_pin(self):
        engine = Engine("not-called")
        with patch.object(engine, "compile_text", return_value=COMPILED) as compile, \
                patch.object(engine, "_pure_protocol", return_value=REPLY) as run:
            self.assertEqual(engine.contract_text(TEXT), COMPILED["contract"])
            run.assert_not_called()
            with self.assertRaisesRegex(EngineError, "invalid_version"):
                engine.run_text(TEXT, INPUT, expect_plan="b" * 64)
            run.assert_not_called()
            self.assertEqual(engine.run_text(TEXT, INPUT), OUTPUT)
            compile.assert_called_with(TEXT)
            run.assert_called_once_with("run", {"formula": COMPILED["formula"],
                                                "inputs": INPUT, "expect_plan": PIN})
            run.return_value = dict(REPLY, plan_hash="b" * 64)
            with self.assertRaisesRegex(EngineError, "invalid_engine_response"):
                engine.run_text(TEXT, INPUT)

    def test_async_pinned_and_cancel_before_run(self):
        async def trial():
            engine = AsyncEngine("not-called")
            with patch.object(engine, "compile_text", new_callable=AsyncMock, return_value=COMPILED), \
                    patch.object(engine, "run_pinned", new_callable=AsyncMock, return_value=OUTPUT) as run:
                self.assertEqual(await engine.contract_text(TEXT), COMPILED["contract"])
                run.assert_not_awaited()
                with self.assertRaisesRegex(EngineError, "invalid_version"):
                    await engine.run_text(TEXT, INPUT, expect_plan="b" * 64)
                run.assert_not_awaited()
                self.assertEqual(await engine.run_text(TEXT, INPUT), OUTPUT)
                run.assert_awaited_once_with(COMPILED["formula"], INPUT, expect_plan=PIN)
            with patch.object(engine, "compile_text", new_callable=AsyncMock, side_effect=asyncio.CancelledError), \
                    patch.object(engine, "run_pinned", new_callable=AsyncMock) as run:
                with self.assertRaises(asyncio.CancelledError):
                    await engine.run_text(TEXT, INPUT)
                run.assert_not_awaited()
        asyncio.run(trial())

    def test_nested_serialization_fails_before_compilation(self):
        bad_values = (object(), float("nan"), "\ud800")

        async def trial():
            engine = AsyncEngine("not-called")
            with patch.object(engine, "compile_text", new_callable=AsyncMock) as compile:
                for bad in bad_values:
                    with self.assertRaisesRegex(EngineError, "invalid_input"):
                        await engine.run_text(TEXT, {"rows": [{"bad": bad}]})
                compile.assert_not_awaited()

        engine = Engine("not-called")
        with patch.object(engine, "compile_text") as compile:
            for bad in bad_values:
                with self.assertRaisesRegex(EngineError, "invalid_input"):
                    engine.run_text(TEXT, {"rows": [{"bad": bad}]})
            compile.assert_not_called()
        asyncio.run(trial())

    def test_async_pending_cancel_between_compile_and_run(self):
        async def complete_compile(_):
            task = asyncio.current_task()
            assert task is not None
            task.cancel()
            return COMPILED

        async def trial():
            engine = AsyncEngine("not-called")
            with patch.object(engine, "compile_text", side_effect=complete_compile), \
                    patch.object(engine, "run_pinned", new_callable=AsyncMock) as run:
                task = asyncio.create_task(engine.run_text(TEXT, INPUT))
                with self.assertRaises(asyncio.CancelledError):
                    await task
                run.assert_not_awaited()
        asyncio.run(trial())
