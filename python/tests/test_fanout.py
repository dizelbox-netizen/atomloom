import hashlib
import json
import os
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

from atomloom import Engine, EngineError

ROOT = Path(__file__).resolve().parents[2]
BINARY = os.getenv("ATOMLOOM_TEST_BINARY")
PIN = "0a" * 32
PLAN = "1b" * 32
DRAFT = {"sha256": PIN, "plan_sha256": PLAN, "candidates": 4}
SUMMARY = {
    "schema": 1, "sha256": PIN, "plan_sha256": PLAN, "passed": True,
    "cases": 4, "correct": 4, "wrong": 0, "missing": 0, "violations": 0,
}


class FanoutSDKTest(unittest.TestCase):
    def test_fixed_argv_and_reports(self):
        e = Engine()
        goal, train, validation, out, oracle = (Path(name) for name in (
            "goal", "train", "validation", "--explicit new artifact", "oracle",
        ))
        with patch.object(e, "_call", return_value=DRAFT) as call:
            self.assertEqual(e.synthesize_fanout(goal, train, validation, out=out),
                             {"artifact_sha256": PIN, "plan_sha256": PLAN, "candidates": 4})
            call.assert_called_once_with([
                "synthesize-fanout", str(goal.absolute()), str(train.absolute()),
                str(validation.absolute()), "--out", str(out.absolute()),
            ], strict_json=True)
        with patch.object(e, "_call", return_value=SUMMARY) as call:
            checked = e.verify_fanout(out, oracle, sha256=PIN)
            self.assertEqual(checked, {
                "artifact_sha256": PIN, "plan_sha256": PLAN, "passed": True,
                "cases": 4, "correct": 4, "wrong": 0, "missing": 0, "violations": 0,
            })
            call.assert_called_once_with([
                "verify-fanout", str(out.absolute()), PIN, str(oracle.absolute()), "--summary",
            ], strict_json=True)

    def test_bad_inputs_and_untrusted_reply_shapes(self):
        e = Engine()
        with patch.object(e, "_call") as call:
            for bad in ("", "bad\0"):
                with self.assertRaisesRegex(EngineError, "invalid_input"):
                    e.synthesize_fanout("goal", "train", "validation", out=bad)
            for bad in ("A" * 64, PIN + "\n", True):
                with self.assertRaisesRegex(EngineError, "invalid_input"):
                    e.verify_fanout("artifact", "oracle", sha256=bad)
            call.assert_not_called()
        for reply in (None, dict(DRAFT, candidates=True), dict(DRAFT, candidates=129),
                      dict(DRAFT, sha256="bad"), dict(DRAFT, raw="not returned")):
            with patch.object(e, "_call", return_value=reply):
                with self.assertRaisesRegex(EngineError, "invalid_engine_response"):
                    e.synthesize_fanout("goal", "train", "validation", out="new")
        for reply in (
            None, dict(SUMMARY, schema=True), dict(SUMMARY, schema=2),
            dict(SUMMARY, cases=25), dict(SUMMARY, cases=1),
            dict(SUMMARY, passed=False), dict(SUMMARY, passed=1),
            dict(SUMMARY, wrong=True), dict(SUMMARY, wrong=-1),
            dict(SUMMARY, correct=3), dict(SUMMARY, sha256="3a" * 32),
            dict(SUMMARY, data={"example": True}),
        ):
            with patch.object(e, "_call", return_value=reply):
                with self.assertRaisesRegex(EngineError, "invalid_engine_response"):
                    e.verify_fanout("artifact", "oracle", sha256=PIN)
        with patch.object(e, "_call", side_effect=EngineError("conflict", stage="private", node="private")):
            with self.assertRaises(EngineError) as caught:
                e.verify_fanout("artifact", "oracle", sha256=PIN)
            self.assertEqual((caught.exception.code, caught.exception.stage, caught.exception.node),
                             ("conflict", "", ""))

    @unittest.skipUnless(BINARY, "build the Go binary and set ATOMLOOM_TEST_BINARY")
    def test_native_fixture_and_failed_holdout(self):
        f = ROOT / "examples" / "typed-fanout-synthesis"
        goal, train, validation, holdout = (f / (name + ".json") for name in (
            "goal", "train", "validation", "holdout",
        ))
        engine = Engine(BINARY)
        raw_holdout = holdout.read_bytes()
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            out = root / "draft.json"
            draft = engine.synthesize_fanout(goal, train, validation, out=out)
            frozen = out.read_bytes()
            pin = hashlib.sha256(frozen).hexdigest()
            self.assertEqual(pin, draft["artifact_sha256"])
            with self.assertRaisesRegex(EngineError, "conflict"):
                engine.synthesize_fanout(goal, train, validation, out=out)
            checked = engine.verify_fanout(out, holdout, sha256=pin)
            self.assertEqual(checked, {
                "artifact_sha256": pin, "plan_sha256": draft["plan_sha256"], "passed": True,
                "cases": 4, "correct": 4, "wrong": 0, "missing": 0, "violations": 0,
            })
            wrong_pin = ("1" if pin[0] == "0" else "0") + pin[1:]
            never_read = root / "missing-oracle.json"
            with self.assertRaisesRegex(EngineError, "conflict"):
                engine.verify_fanout(out, never_read, sha256=wrong_pin)
            new_oracle = json.loads(raw_holdout)
            new_oracle[0]["expected"]["count"] += 1
            wrong = root / "wrong-oracle.json"
            wrong.write_text(json.dumps(new_oracle), encoding="utf-8")
            before_wrong = wrong.read_bytes()
            declined = engine.verify_fanout(out, wrong, sha256=pin)
            self.assertEqual(declined, dict(checked, passed=False, correct=3, wrong=1))
            self.assertEqual(out.read_bytes(), frozen)
            self.assertEqual(wrong.read_bytes(), before_wrong)
            self.assertEqual(holdout.read_bytes(), raw_holdout)
            self.assertEqual({p.name for p in root.iterdir()}, {"draft.json", "wrong-oracle.json"})
