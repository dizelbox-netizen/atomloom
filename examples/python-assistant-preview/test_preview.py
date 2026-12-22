import json
import os
import unittest
from unittest.mock import AsyncMock

from atomloom import AsyncEngine, Engine, EngineError
from preview import ROOT, preview

BINARY = os.getenv("ATOMLOOM_TEST_BINARY")


class AssistantPreviewTests(unittest.IsolatedAsyncioTestCase):
    async def test_unknown_task_does_not_call_sdk(self):
        engine = AsyncMock(spec=AsyncEngine)
        with self.assertRaises(EngineError) as cm:
            await preview(engine, "../flow.loom.json")
        self.assertEqual((cm.exception.code, cm.exception.stage), ("unknown_task", "select"))
        engine.validate.assert_not_called()
        engine.run_pinned.assert_not_called()

    async def test_validation_failure_stops_execution_and_preserves_error(self):
        engine = AsyncMock(spec=AsyncEngine)
        err = EngineError("invalid_input", stage="validation", node="candidates")
        engine.validate.side_effect = err
        with self.assertRaises(EngineError) as cm:
            await preview(engine, "review-queue", {"items": []})
        self.assertIs(cm.exception, err)
        engine.run_pinned.assert_not_called()

    async def test_run_receives_the_same_snapshot(self):
        engine = AsyncMock(spec=AsyncEngine)
        inputs = {"items": [{"id": "kept"}]}

        async def validate(formula, snapshot):
            inputs["items"][0]["id"] = "changed in caller"
            return {"inputs_checked": True, "plan_hash": "a" * 64}

        engine.validate.side_effect = validate
        engine.run_pinned.return_value = {"count": 1}
        await preview(engine, "review-queue", inputs)
        self.assertEqual(engine.validate.await_args.args, engine.run_pinned.await_args.args)
        self.assertEqual(engine.run_pinned.await_args.kwargs, {"expect_plan": "a" * 64})
        self.assertEqual(engine.run_pinned.await_args.args[1], {"items": [{"id": "kept"}]})

    @unittest.skipUnless(BINARY, "set ATOMLOOM_TEST_BINARY to a built local CLI")
    async def test_real_cli_preview_and_validation(self):
        engine = AsyncEngine(BINARY)
        found = await preview(engine, "review-queue")
        expected = json.loads((ROOT / "expected.json").read_bytes())
        inputs = json.loads((ROOT / "input.json").read_bytes())
        sync = Engine(BINARY)
        self.assertEqual(found["state"], "preview")
        self.assertEqual(found["outputs"], expected)
        self.assertEqual(found["outputs"], sync.run(ROOT / "flow.loom.json", inputs))
        self.assertEqual(found["plan_hash"], sync.validate(ROOT / "flow.loom.json", inputs)["hash"])
        formula = json.loads((ROOT / "flow.loom.json").read_bytes())
        formula["name"] += "_changed"
        with self.assertRaises(EngineError) as drift:
            await engine.run_pinned(formula, inputs, expect_plan=found["plan_hash"])
        self.assertEqual(drift.exception.code, "invalid_version")
        for row, exact in zip(found["outputs"]["candidates"], [9223372036854775807, 9007199254740993]):
            self.assertIs(type(row["source_revision"]), int)
            self.assertEqual(row["source_revision"], exact)
        with self.assertRaises(EngineError) as cm:
            await preview(engine, "review-queue", {"items": False})
        self.assertEqual(cm.exception.code, "invalid_input")
