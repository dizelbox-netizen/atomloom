import hashlib
import json
import os
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

from atomloom import Engine, EngineError

BINARY = os.getenv("ATOMLOOM_TEST_BINARY")
FIXTURE = Path(__file__).resolve().parents[2] / "examples" / "backward-expression"
PIN, PLAN = "a" * 64, "b" * 64
DRAFT = {"schema": 1, "sha256": PIN, "plan_sha256": PLAN, "calls": 2, "candidates": 4, "search_states": 16}
RESULT = {"schema": 1, "sha256": PIN, "plan_sha256": PLAN, "passed": True,
          "cases": 2, "correct": 2, "wrong": 0, "missing": 0, "violations": 0}


class ExpressionSDKTest(unittest.TestCase):
    def test_fixed_native_arguments_and_typed_projections(self):
        e = Engine()
        goal, train, validation, out, holdout = (Path(name) for name in (
            "goal", "train", "validation", "--explicit new draft", "held-out",
        ))
        with patch.object(e, "_call", return_value=DRAFT) as call:
            self.assertEqual(e.synthesize_expression(goal, train, validation, out=out), {
                "artifact_sha256": PIN, "plan_sha256": PLAN, "calls": 2,
                "candidates": 4, "search_states": 16,
            })
            call.assert_called_once_with([
                "synthesize-expression", str(goal.absolute()), str(train.absolute()),
                str(validation.absolute()), "--out", str(out.absolute()),
            ], strict_json=True)
        with patch.object(e, "_call", return_value=RESULT) as call:
            self.assertEqual(e.verify_expression(out, holdout, expected_sha256=PIN), {
                "artifact_sha256": PIN, "plan_sha256": PLAN, "passed": True,
                "cases": 2, "correct": 2, "wrong": 0, "missing": 0, "violations": 0,
            })
            call.assert_called_once_with([
                "verify-expression", str(out.absolute()), PIN, str(holdout.absolute()),
            ], strict_json=True)

    def test_invalid_arguments_and_exact_response_invariants(self):
        e = Engine()
        with patch.object(e, "_call") as call:
            for invalid in ("A" * 64, PIN + "\n", True):
                with self.assertRaisesRegex(EngineError, "invalid_input"):
                    e.verify_expression("artifact", "holdout", expected_sha256=invalid)
            with self.assertRaisesRegex(EngineError, "invalid_input"):
                e.synthesize_expression("goal", "train", "validation", out="bad\0")
            call.assert_not_called()
        for reply in (
            None, dict(DRAFT, schema=True), dict(DRAFT, schema=2), dict(DRAFT, sha256="A" * 64),
            dict(DRAFT, calls=True), dict(DRAFT, calls=5), dict(DRAFT, search_states=4097),
            dict(DRAFT, candidates=129), dict(DRAFT, candidates=1, search_states=1), dict(DRAFT, search_states=3), dict(DRAFT, formula={}),
        ):
            with self.subTest(reply=reply), patch.object(e, "_call", return_value=reply):
                with self.assertRaisesRegex(EngineError, "invalid_engine_response"):
                    e.synthesize_expression("goal", "train", "validation", out="out")
        for reply in (
            None, dict(RESULT, schema=True), dict(RESULT, passed=1), dict(RESULT, passed=False),
            dict(RESULT, cases=25, correct=25), dict(RESULT, cases=1, correct=1),
            dict(RESULT, wrong=True), dict(RESULT, correct=1), dict(RESULT, missing=-1),
            dict(RESULT, sha256=PLAN), dict(RESULT, examples=[]),
        ):
            with self.subTest(reply=reply), patch.object(e, "_call", return_value=reply):
                with self.assertRaisesRegex(EngineError, "invalid_engine_response"):
                    e.verify_expression("artifact", "holdout", expected_sha256=PIN)
        with patch.object(e, "_call", side_effect=EngineError("conflict", stage="private", node="private")):
            with self.assertRaises(EngineError) as caught:
                e.verify_expression("artifact", "holdout", expected_sha256=PIN)
            self.assertEqual((caught.exception.code, caught.exception.stage, caught.exception.node),
                             ("conflict", "", ""))

    @unittest.skipUnless(BINARY, "build the Go binary and set ATOMLOOM_TEST_BINARY")
    def test_one_public_goal_selects_two_plans_with_independent_oracles(self):
        engine = Engine(BINARY)
        goal = FIXTURE / "goal.json"
        labels = ("flat", "per-unit")
        seen = set()
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            for name in labels:
                train, validation, holdout = [FIXTURE / f"{name}-{split}.json"
                                              for split in ("train", "validation", "holdout")]
                draft = root / f"{name}.json"
                created = engine.synthesize_expression(goal, train, validation, out=draft)
                data = draft.read_bytes()
                pin = hashlib.sha256(data).hexdigest()
                self.assertEqual(created["artifact_sha256"], pin)
                self.assertEqual(created["calls"], 2)
                seen.add(created["plan_sha256"])
                with self.assertRaisesRegex(EngineError, "conflict"):
                    engine.synthesize_expression(goal, train, validation, out=draft)
                checked = engine.verify_expression(draft, holdout, expected_sha256=pin)
                self.assertEqual(checked, {
                    "artifact_sha256": pin, "plan_sha256": created["plan_sha256"], "passed": True,
                    "cases": 2, "correct": 2, "wrong": 0, "missing": 0, "violations": 0,
                })
                wrong_pin = ("1" if pin[0] == "0" else "0") + pin[1:]
                with self.assertRaisesRegex(EngineError, "conflict"):
                    engine.verify_expression(draft, root / "absent.json", expected_sha256=wrong_pin)
                original = holdout.read_bytes()
                wrong = json.loads(original)
                wrong[0]["expected"]["result"]["minor"] += 1
                oracle = root / f"{name}-changed.json"
                oracle.write_text(json.dumps(wrong), encoding="utf-8")
                self.assertEqual(engine.verify_expression(draft, oracle, expected_sha256=pin),
                                 dict(checked, passed=False, correct=1, wrong=1))
                self.assertEqual(draft.read_bytes(), data)
                self.assertEqual(holdout.read_bytes(), original)
            self.assertEqual(len(seen), 2)
            self.assertEqual({p.name for p in root.iterdir()},
                             {f"{name}{suffix}.json" for name in labels for suffix in ("", "-changed")})
