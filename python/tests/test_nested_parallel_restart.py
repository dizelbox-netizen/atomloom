"""Run the public shipping example with the stock binary and the SDK."""

import asyncio
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest

import atomloom
from atomloom import AsyncEngine, Engine, EngineError, TracedRunError

BINARY = os.getenv("ATOMLOOM_TEST_BINARY")
ROOT = Path(__file__).resolve().parents[2] / "examples" / "nested-parallel-restart"
FLOW = ROOT / "flow.loom"
INPUT = ROOT / "input.json"
EXPECTED = {"ground": {"cents": 525}, "express": {"cents": 750}}
UNIX = sys.platform.startswith(("darwin", "linux", "freebsd"))


@unittest.skipUnless(BINARY, "build the Go binary and set ATOMLOOM_TEST_BINARY")
class NestedParallelSDKTest(unittest.TestCase):
    def setUp(self):
        self.binary = Path(BINARY).resolve(strict=True)
        self.engine = Engine(self.binary)
        self.inputs = json.loads(INPUT.read_bytes())
        self.compiled = self.engine.compile_text(FLOW.read_text(encoding="utf-8"))

    def example(self, *args):
        with tempfile.TemporaryDirectory() as tmp:
            process = subprocess.run(
                [sys.executable, "-B", ROOT / "sdk.py", self.binary, *args],
                cwd=tmp, env=dict(os.environ, TMPDIR=tmp, PYTHONPATH=str(Path(atomloom.__file__).resolve().parents[1])),
                stdin=subprocess.DEVNULL, capture_output=True, check=True, timeout=30,
            )
            self.assertFalse(process.stderr)
            self.assertEqual(list(Path(tmp).iterdir()), [])
            return json.loads(process.stdout)

    def test_example_compares_cli_and_sdk_from_another_directory(self):
        self.assertEqual(self.example(), EXPECTED)
        with tempfile.TemporaryDirectory() as tmp:
            other = Path(tmp) / "more cartons.json"
            other.write_text(json.dumps(dict(self.inputs, cartons="4")), encoding="utf-8")
            self.assertEqual(self.example("--input", other), {"ground": {"cents": 700}, "express": {"cents": 1000}})

    def test_both_branches_call_one_shared_definition(self):
        formula = self.compiled["formula"]
        inspected = self.engine.inspect_formula(formula, self.inputs)
        join = next(s for s in inspected["steps"] if s["id"] == "quotes")
        self.assertEqual(join["operator"], "parallel")
        self.assertEqual(join["targets"], {"main": "shipping.ground@1.0.0", "express": "shipping.express@1.0.0"})
        self.assertEqual(set(join["nested_plans"]), {"main", "express"})
        self.assertEqual(len(set(join["nested_plans"].values())), 2)
        for target in join["targets"].values():
            child = formula["definitions"][target]
            self.assertIn("shipping.quote@1.0.0", [s["use"] for s in child["steps"]])
        self.assertEqual(inspected["plan_hash"], self.compiled["plan_hash"])

        async def run():
            return await AsyncEngine(self.binary).run_pinned(formula, self.inputs, expect_plan=inspected["plan_hash"])

        self.assertEqual(asyncio.run(run()), EXPECTED)
        del formula["definitions"]["shipping.quote@1.0.0"]
        with self.assertRaisesRegex(EngineError, "invalid_version"):
            self.engine.validate(formula)

    def test_bad_rate_cannot_complete_the_join(self):
        for branch in ("ground", "express"):
            bad = dict(self.inputs, rates=dict(self.inputs["rates"], **{branch: "invalid"}))
            with self.subTest(branch=branch), self.assertRaises(TracedRunError) as failed:
                self.engine.run_traced(self.compiled["formula"], bad, expect_plan=self.compiled["plan_hash"])
            self.assertEqual(failed.exception.code, "invalid_input")
            self.assertEqual([step["id"] for step in failed.exception.trace["steps"]], ["count"])

    @unittest.skipUnless(UNIX, "local Unix checkpoint store required")
    def test_resume_after_join_matches_uninterrupted_result(self):
        self.assertEqual(self.example("--resume"), EXPECTED)

    @unittest.skipUnless(UNIX, "local Unix checkpoint store required")
    def test_async_start_then_sync_resume_rejects_a_changed_shared_child(self):
        pin = self.compiled["plan_hash"]
        with tempfile.TemporaryDirectory() as tmp:
            store = Path(tmp) / "store"
            changed = Path(tmp) / "changed.loom"
            changed.write_text(FLOW.read_text(encoding="utf-8").replace("integer.multiply@", "integer.add@"),
                               encoding="utf-8")
            other = self.engine.compile_text(changed.read_text(encoding="utf-8"))["plan_hash"]
            self.assertNotEqual(pin, other)

            async def start():
                return await AsyncEngine(self.binary).checkpoint_start(
                    store, "shipping", FLOW, INPUT, expect_plan=pin,
                    steps=100, bytes=65536, retries=2, timeout_ms=4000, workers=2,
                )

            status = asyncio.run(start())
            self.assertEqual((status["total"], status["completed"]), (4, 0))
            first = self.engine.checkpoint_advance(
                store, "shipping", FLOW, revision=status["revision"], expect_plan=pin,
            )
            with self.assertRaisesRegex(EngineError, "invalid_version"):
                self.engine.checkpoint_advance(store, "shipping", changed, revision=first["revision"], expect_plan=other)
            self.assertEqual(self.engine.checkpoint_status(store, "shipping"), first)
            joined = self.engine.checkpoint_advance(
                store, "shipping", FLOW, revision=first["revision"], expect_plan=pin,
            )
            self.assertEqual(joined["completed"], 2)
            with self.assertRaisesRegex(EngineError, "source_unavailable"):
                self.engine.checkpoint_result(store, "shipping")
