from dataclasses import replace
from hashlib import sha256
import json
import os
from pathlib import Path
import unittest
from unittest.mock import patch

from atomloom import AsyncEngine, Engine, EngineError
from atomloom.reviewed_catalog import ReviewedFormula
from draft_route import DEMO_INPUT, FIXTURES, quote_goal, route_quote

BINARY = os.getenv("ATOMLOOM_TEST_BINARY")


@unittest.skipUnless(BINARY, "set ATOMLOOM_TEST_BINARY to a built local CLI")
class AssistantDraftRouteTest(unittest.IsolatedAsyncioTestCase):
    async def asyncSetUp(self):
        self.reader = AsyncEngine(BINARY)
        self.lab = Engine(BINARY)

    async def candidate(self, name, intent=None):
        goal = quote_goal()
        formula = {
            "schema": 1, "name": name, "inputs": dict(goal.inputs),
            "steps": [], "outputs": {"result": {"ref": "inputs.base"}},
        }
        raw = json.dumps(formula, separators=(",", ":")).encode()
        pin = (await self.reader.validate(formula, DEMO_INPUT))["plan_hash"]
        return ReviewedFormula(name, intent or goal.intent, dict(goal.inputs), dict(goal.outputs),
                               raw, sha256(raw).hexdigest(), pin)

    async def test_no_match_requires_opt_in_and_separate_pinned_holdout(self):
        other_goal = await self.candidate("other-goal", "other")
        with (patch.object(self.lab, "_call", wraps=self.lab._call) as local,
              patch.object(self.reader, "_call", wraps=self.reader._call) as wire):
            self.assertEqual(await route_quote(self.reader, self.lab, [other_goal], DEMO_INPUT),
                             {"state": "draft_needed"})
            local.assert_not_called()
            wire.assert_not_called()
            got = await route_quote(self.reader, self.lab, [other_goal], DEMO_INPUT, make_draft=True)
            wire.assert_not_called()
            self.assertEqual(set(got), {"state", "plan_hash", "cases", "correct"})
            self.assertEqual((got["state"], got["cases"], got["correct"]), ("draft_verified", 2, 2))
            self.assertRegex(got["plan_hash"], r"^[a-f0-9]{64}$")
            make, verify = [call.args[0] for call in local.call_args_list]
            self.assertEqual(make[:5], ["synthesize-expression", str(FIXTURES / "goal.json"),
                                       str(FIXTURES / "flat-train.json"),
                                       str(FIXTURES / "flat-validation.json"), "--out"])
            self.assertEqual(verify[:2], ["verify-expression", make[5]])
            self.assertRegex(verify[2], r"^[a-f0-9]{64}$")
            self.assertEqual(verify[3:], [str(FIXTURES / "flat-holdout.json")])
            self.assertFalse(Path(make[5]).exists())

    async def test_match_ambiguity_drift_and_bad_catalog_never_draft(self):
        a = await self.candidate("reviewed-a")
        b = await self.candidate("reviewed-b")
        self.assertNotEqual(a.plan_sha256, b.plan_sha256)
        with (patch.object(self.lab, "_call", wraps=self.lab._call) as local,
              patch.object(self.reader, "_call", wraps=self.reader._call) as wire):
            async def choose(entries):
                return await route_quote(self.reader, self.lab, entries, DEMO_INPUT, make_draft=True)

            self.assertEqual(await choose([a]), {"state": "review_candidate", "formula_id": a.id,
                                                  "plan_hash": a.plan_sha256})
            self.assertEqual(await choose([a, b]), {"state": "ambiguous"})
            self.assertEqual(await choose([replace(a, plan_sha256="0" * 64)]),
                             {"state": "catalog_review_required"})
            with self.assertRaisesRegex(EngineError, "invalid_catalog"):
                await choose([replace(a, source_sha256="0" * 64)])
            with patch.object(self.reader, "validate", side_effect=EngineError("transport_failed")):
                with self.assertRaisesRegex(EngineError, "transport_failed"):
                    await choose([a])
            local.assert_not_called()
            self.assertEqual([call.args[0] for call in wire.call_args_list],
                             ["validate", "explain"] * 3 + ["validate"])
