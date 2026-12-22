import asyncio
import copy
import json
import os
from pathlib import Path
from tempfile import TemporaryDirectory
import unittest
from unittest.mock import patch

from atomloom import AsyncEngine, Engine, EngineError, FamilyReviewCandidate, FamilyReviewReport

P = "214d5fecad162578707eb672a43999676d1af2bb64c425047e904269bd1018ea"
Q = "56213a54ae4d567655ac07763e57e38a1fbd28104da8db7edc08b63a8555e5b8"
ROOT = Path(__file__).resolve().parents[2] / "examples" / "draft-family-review"
ARGS = (ROOT / "contract.json", ROOT / "cases.json",
        (FamilyReviewCandidate(ROOT / "p.loom", P), FamilyReviewCandidate(ROOT / "q.loom", Q)))


def report():
    def fold(index, status, pin=None):
        row = {"family_index": index, "status": status, "calibration_cases": 2,
               "held_cases": 1, "calibration_correct": 1 if pin else 0,
               "held_correct": int(bool(pin)), "held_wrong": 0, "held_failed": 0}
        return {**row, "selected_plan": pin} if pin else row
    return {"status": "review_only", "candidates": 2, "cases": 3, "evaluations": 13,
            "folds": [fold(0, "evaluated", P), fold(1, "ambiguous"), fold(2, "no_selection")]}


class FamilyReviewWireTest(unittest.IsolatedAsyncioTestCase):
    async def test_one_fixed_invocation_and_sanitized_errors(self):
        sync, async_ = Engine("unused"), AsyncEngine("unused")
        args = ["review-draft-families", str(ARGS[0]), str(ARGS[1]),
                "--candidate", str(ROOT / "p.loom"), P, "--candidate", str(ROOT / "q.loom"), Q]
        with patch.object(sync, "_call", return_value=report()) as a:
            with patch.object(async_, "_local_command", return_value=report()) as b:
                self.assertEqual(sync.review_draft_families(*ARGS), await async_.review_draft_families(*ARGS))
                a.assert_called_once_with(args, strict_json=True)
                b.assert_awaited_once_with(args, strict_json=True)
        opaque = EngineError("private-value", node="private-node")
        with patch.object(sync, "_call", side_effect=opaque) as a:
            with self.assertRaisesRegex(EngineError, "^AtomLoom: engine_failed$") as got:
                sync.review_draft_families(*ARGS)
            self.assertEqual(got.exception.node, "")
            a.assert_called_once()
        with patch.object(async_, "_local_command", side_effect=opaque) as b:
            with self.assertRaisesRegex(EngineError, "^AtomLoom: engine_failed$"):
                await async_.review_draft_families(*ARGS)
            b.assert_awaited_once()
        with patch.object(async_, "_local_command", side_effect=asyncio.CancelledError) as b:
            with self.assertRaises(asyncio.CancelledError):
                await async_.review_draft_families(*ARGS)
            b.assert_awaited_once()

    async def test_invalid_arguments_and_reports_fail_closed(self):
        sync, async_ = Engine("unused"), AsyncEngine("unused")
        with patch.object(sync, "_call") as a, patch.object(async_, "_local_command") as b:
            for bad in ((None, *ARGS[1:]), (*ARGS[:2], (ARGS[2][0], ARGS[2][0])),
                        (*ARGS[:2], (ARGS[2][0], FamilyReviewCandidate("x", True)))):
                with self.assertRaisesRegex(EngineError, "invalid_input"):
                    sync.review_draft_families(*bad)
                with self.assertRaisesRegex(EngineError, "invalid_input"):
                    await async_.review_draft_families(*bad)
            a.assert_not_called()
            b.assert_not_awaited()
        changes = [
            (None, "extra", "private"), (None, "status", "approved"),
            (None, "cases", True), (None, "evaluations", 12), (None, "candidates", 3),
            (0, "selected_plan", "0" * 64), (0, "family_index", 1),
            (0, "held_wrong", 1), (0, "calibration_cases", 0),
            (1, "selected_plan", Q), (1, "held_wrong", 1), (2, "calibration_correct", 1),
        ]
        for index, key, value in changes:
            raw = report()
            target = raw if index is None else raw["folds"][index]
            target[key] = value
            with patch.object(sync, "_call", return_value=copy.deepcopy(raw)):
                with self.assertRaisesRegex(EngineError, "^AtomLoom: invalid_engine_response$"):
                    sync.review_draft_families(*ARGS)


@unittest.skipUnless(os.environ.get("ATOMLOOM_TEST_BINARY"), "requires explicit trusted stock CLI")
class FamilyReviewNativeTest(unittest.IsolatedAsyncioTestCase):
    async def test_installed_family_review(self):
        binary = Path(os.environ["ATOMLOOM_TEST_BINARY"]).resolve(strict=True)
        sync, async_ = Engine(binary), AsyncEngine(binary)
        got = sync.review_draft_families(*ARGS)
        self.assertIsInstance(got, FamilyReviewReport)
        self.assertEqual(got, await async_.review_draft_families(*ARGS))
        self.assertEqual(got.evaluations, 25)
        self.assertEqual([(f.selected_plan, f.held_correct, f.held_wrong) for f in got.folds],
                         [(Q, 0, 3), (P, 0, 1), (P, 0, 1)])
        self.assertNotIn("fixture-", repr(got))
        stale = (ARGS[2][0], FamilyReviewCandidate(ARGS[2][1].formula, "0" * 64))
        with self.assertRaisesRegex(EngineError, "^AtomLoom: conflict$"):
            await async_.review_draft_families(*ARGS[:2], stale)
        with TemporaryDirectory() as directory:
            rows = json.loads(ARGS[1].read_bytes())
            for row, group in zip(rows, ("a", "a", "b", "c", "c"), strict=True):
                row["family"] = group
            tie = Path(directory) / "tie.json"
            tie.write_text(json.dumps(rows), encoding="utf-8")
            tied = await async_.review_draft_families(ARGS[0], tie, ARGS[2])
            self.assertEqual((tied.evaluations, tied.folds[1].status, tied.folds[1].selected_plan),
                             (24, "ambiguous", None))
