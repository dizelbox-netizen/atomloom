import asyncio
from hashlib import sha256
import json
import os
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

from atomloom import AsyncEngine, Engine, EngineError

BINARY = os.getenv("ATOMLOOM_TEST_BINARY")


class StudioWorkspaceSDKTest(unittest.TestCase):
    def test_check_and_run_have_separate_fixed_capabilities(self):
        e = Engine("unused")
        with patch.object(e, "_call") as spawn:
            with self.assertRaises(EngineError) as bad:
                e.run_workspace("example.json", expect_plan="wrong")
            self.assertEqual(bad.exception.code, "invalid_input")
            spawn.assert_not_called()
        with patch.object(e, "_call", return_value=[]):
            with self.assertRaises(EngineError) as invalid:
                e.run_workspace("example.json", expect_plan="a" * 64)
            self.assertEqual(invalid.exception.code, "invalid_engine_response")

    @unittest.skipUnless(BINARY, "installed CLI needed")
    def test_exact_shared_workspace_bytes(self):
        binary = Path(BINARY).resolve()
        engine = Engine(binary)
        formula = "loom 1; formula from_studio; input n: int64; let x = integer.add@1.0.0(left = $inputs.n, right = 0); output n = $steps.x;"
        content = {"format":"atomloom.studio.workspace", "version":1,
                   "formula":formula, "inputs": '{"n":9223372036854775807}'}
        with tempfile.TemporaryDirectory() as work:
            path = Path(work) / "form and inputs.json"
            path.write_text(json.dumps(content), encoding="utf-8")
            before = path.read_bytes()
            artifact_pin = sha256(before).hexdigest()
            contract = engine.check_workspace(path, expect_workspace=artifact_pin)
            pin = contract["plan_hash"]
            self.assertEqual(contract["formula"], "from_studio")
            self.assertEqual(engine.run_workspace(path, expect_plan=pin, expect_workspace=artifact_pin), {"n": (1 << 63) - 1})

            async def check():
                async_engine = AsyncEngine(binary)
                self.assertEqual(await async_engine.check_workspace(path, expect_workspace=artifact_pin), contract)
                self.assertEqual(await async_engine.run_workspace(path, expect_plan=pin, expect_workspace=artifact_pin), {"n": (1 << 63) - 1})
                with self.assertRaises(EngineError) as wrong:
                    await async_engine.run_workspace(path, expect_plan="0" * 64)
                self.assertEqual(wrong.exception.code, "invalid_version")

            asyncio.run(check())
            self.assertEqual(path.read_bytes(), before)
            edited = before.replace(b"9223372036854775807", b"9223372036854775806")
            path.write_bytes(edited)
            self.assertEqual(engine.check_workspace(path), contract)
            for action in (lambda: engine.check_workspace(path, expect_workspace=artifact_pin),
                           lambda: engine.run_workspace(path, expect_plan=pin, expect_workspace=artifact_pin),
                           lambda: asyncio.run(AsyncEngine(binary).run_workspace(
                               path, expect_plan=pin, expect_workspace=artifact_pin))):
                with self.assertRaisesRegex(EngineError, "conflict"):
                    action()
            self.assertEqual(path.read_bytes(), edited)
