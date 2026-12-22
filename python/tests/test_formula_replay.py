import asyncio
from copy import deepcopy
from dataclasses import FrozenInstanceError
import os
from pathlib import Path
from tempfile import TemporaryDirectory
import unittest
from unittest.mock import AsyncMock, patch

from atomloom import AsyncEngine, Engine, EngineError, FormulaReplayCase, FormulaReplayReport

BINARY = os.getenv("ATOMLOOM_TEST_BINARY")
FIXTURE = Path(__file__).resolve().parents[2] / "examples" / "pinned-formula-replay"
PLAN = "5e00cbe5e1cd5b5a389fbf7adc60a487d5c633b1bf49a74e73870a99cf2d0cf4"
CASES = "6c7b2816ae3a75c536c96a9613a3d28f38ed04aeedef4751dc3988d716df33dc"
PINS = {"expect_plan": PLAN, "expect_cases": CASES}
WIRE = {
    "schema": 1, "plan_hash": PLAN, "cases_sha256": CASES, "correct": 1, "wrong": 1, "rejected": 1,
    "cases": [{"case_index": 0, "outcome": "correct"},
              {"case_index": 1, "outcome": "wrong", "wrong_outputs": ["next"]},
              {"case_index": 2, "outcome": "rejected", "error_code": "invalid_input"}],
}
EXPECTED = FormulaReplayReport(1, PLAN, CASES, 1, 1, 1, (
    FormulaReplayCase(0, "correct"),
    FormulaReplayCase(1, "wrong", wrong_outputs=("next",)),
    FormulaReplayCase(2, "rejected", error_code="invalid_input"),
))


class FormulaReplaySDKTest(unittest.TestCase):
    def test_paths_pins_and_frozen_report(self):
        e = Engine("unused")
        names = ("contract.json", "formula with spaces.loom", "cases.json")
        with patch.object(e, "_call", return_value=WIRE) as child:
            result = e.replay_formula(*names, **PINS)
            child.assert_called_once_with(
                ["replay-formula", *(str(Path(x).absolute()) for x in names),
                 "--expect-plan", PLAN, "--expect-cases", CASES], strict_json=True
            )
        self.assertEqual(result, EXPECTED)
        with self.assertRaises(FrozenInstanceError):
            result.correct = 9
        for args, kwargs in ((("", *names[1:]), PINS),
                             ((b"contract", *names[1:]), PINS),
                             ((None, *names[1:]), PINS),
                             ((names[0], "x\x00y", names[2]), PINS),
                             (names, dict(PINS, expect_plan=PLAN.upper())),
                             (names, dict(PINS, expect_cases=True))):
            with self.subTest(args=args, kwargs=kwargs), patch.object(e, "_call") as child:
                with self.assertRaisesRegex(EngineError, "invalid_input"):
                    e.replay_formula(*args, **kwargs)
                child.assert_not_called()

    def test_fail_closed_on_bad_receipts(self):
        e = Engine("unused")
        corruptions = [
            lambda v: v.update(schema=True),
            lambda v: v.update(plan_hash="0"*64),
            lambda v: v.update(cases_sha256="0"*64),
            lambda v: v.update(correct=True),
            lambda v: v.update(wrong=0),
            lambda v: v.update(cases=[]),
            lambda v: v.update(cases=v["cases"]*22),
            lambda v: v["cases"][0].update(case_index=False),
            lambda v: v["cases"][1].update(case_index=2),
            lambda v: v["cases"][0].update(outcome="failed"),
            lambda v: v["cases"][0].update(case_id="fixture-private-label"),
            lambda v: v["cases"][1].update(wrong_outputs=["z", "a"]),
            lambda v: v["cases"][1].update(wrong_outputs=["next", "next"]),
            lambda v: v["cases"][1].update(wrong_outputs=["nested.port"]),
            lambda v: v["cases"][1].update(wrong_outputs=[1]),
            lambda v: v["cases"][2].update(error_code="limit"),
            lambda v: v["cases"][2].update(error_code="fixture-private-code"),
            lambda v: v["cases"][2].update(wrong_outputs=["next"]),
        ]
        for change in corruptions:
            wire = deepcopy(WIRE)
            change(wire)
            with patch.object(e, "_call", return_value=wire):
                with self.assertRaisesRegex(EngineError, "invalid_engine_response"):
                    e.replay_formula("contract", "formula", "cases", **PINS)

        names = ["x"*61 + f"{i:03d}" for i in range(128)]
        oversize = dict(WIRE, correct=0, rejected=0, wrong=10, cases=[
            {"case_index": i, "outcome": "wrong", "wrong_outputs": names} for i in range(10)
        ])
        with patch.object(e, "_call", return_value=oversize):
            with self.assertRaisesRegex(EngineError, "invalid_engine_response"):
                e.replay_formula("contract", "formula", "cases", **PINS)

    def test_scrubs_error_context_and_async_parity(self):
        def verify(exc, expected):
            self.assertEqual(exc.code, expected)
            self.assertEqual((exc.stage, exc.node), ("", ""))
            self.assertIsNone(exc.__context__)
            self.assertNotIn("private", str(exc))
        e = Engine("unused")
        unknown = EngineError("private-engine-code", stage="private-stage", node="private-path")
        with patch.object(e, "_call", side_effect=unknown):
            with self.assertRaises(EngineError) as failure:
                e.replay_formula("contract", "formula", "cases", **PINS)
            verify(failure.exception, "invalid_engine_response")

        async def check():
            a = AsyncEngine("unused")
            with patch.object(a, "_local_command", new_callable=AsyncMock, return_value=WIRE) as child:
                self.assertEqual(await a.replay_formula("contract", "formula", "cases", **PINS), EXPECTED)
                self.assertEqual(child.await_args.kwargs, {"strict_json": True})
            with patch.object(a, "_local_command", new_callable=AsyncMock) as child:
                with self.assertRaisesRegex(EngineError, "invalid_input"):
                    await a.replay_formula("contract", "formula", "cases", **dict(PINS, expect_plan="short"))
                child.assert_not_awaited()
            with patch.object(a, "_local_command", new_callable=AsyncMock,
                              return_value=dict(WIRE, cases=[dict(WIRE["cases"][0], input="hidden")])):
                with self.assertRaisesRegex(EngineError, "invalid_engine_response"):
                    await a.replay_formula("contract", "formula", "cases", **PINS)
            for code, expected in (("queue_deadline", "queue_deadline"), ("private-engine-code", "invalid_engine_response")):
                with patch.object(a, "_local_command", new_callable=AsyncMock,
                                  side_effect=EngineError(code, stage="private-stage", node="private-path")):
                    with self.assertRaises(EngineError) as error:
                        await a.replay_formula("contract", "formula", "cases", **PINS)
                    verify(error.exception, expected)
        asyncio.run(check())

    @unittest.skipUnless(BINARY, "local stock binary needed")
    def test_pinned_stock_replay_sync_and_async(self):
        engine = Engine(BINARY)
        contract, source, portable, suite = (
            FIXTURE / name for name in ("contract.json", "flow.loom", "flow.loom.json", "cases.json")
        )
        self.assertEqual(engine.replay_formula(contract, source, suite, **PINS), EXPECTED)
        async def measured():
            engine = AsyncEngine(BINARY)
            self.assertEqual(await engine.replay_formula(contract, portable, suite, **PINS), EXPECTED)
            with self.assertRaisesRegex(EngineError, "conflict"):
                await engine.replay_formula(contract, source, suite, **dict(PINS, expect_plan="0"*64))
        asyncio.run(measured())
        raw = suite.read_bytes()
        with TemporaryDirectory() as d:
            changed = Path(d) / "cases.json"
            changed.write_bytes(raw + b"\n")
            with self.assertRaisesRegex(EngineError, "conflict"):
                engine.replay_formula(contract, source, changed, **PINS)
        self.assertEqual(suite.read_bytes(), raw)
