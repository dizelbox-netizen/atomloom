import asyncio
from hashlib import sha256
import json
import os
from pathlib import Path
from tempfile import TemporaryDirectory
import unittest
from unittest.mock import patch

from atomloom import AsyncEngine, Engine, EngineError
from atomloom._tuning import tuning_report, verified_tuning_report

FILE = "542aed2e2be5e363e7a51ed3c861d8d57e28752ba8629cebdae6052cee59fbbf"
PLAN = "179a4f25fa7d7c246669bb045b6614574c7593ec7b80561e90dd2d899ee5979e"
ROOT = Path(__file__).resolve().parents[2] / "examples" / "tune-int-literal"


class TuningWireTest(unittest.TestCase):
    def test_invalid_args_do_not_dispatch(self):
        e = Engine("unused")
        with patch.object(e, "_call") as call:
            with self.assertRaisesRegex(EngineError, "invalid_input"):
                e.tune_int_literal("request", "incumbent", incumbent_sha256=True, incumbent_plan_sha256=PLAN)
            call.assert_not_called()
        async def check():
            e = AsyncEngine("unused")
            with patch.object(e, "_local_command") as call:
                with self.assertRaisesRegex(EngineError, "invalid_input"):
                    await e.verify_int_literal_tuning("receipt", "before", "after", "regression", "fresh", receipt_sha256="")
                call.assert_not_called()
        asyncio.run(check())

    def test_malformed_wire(self):
        trial = {"value": True, "plan_hash": PLAN, "correct": 0, "failed": 0, "regressions": 0, "improvements": 0}
        report = {"status": "no_improvement", "incumbent_plan": PLAN, "location": {"step": "x", "port": "y"},
                  "cases": 1, "trial_count": 1, "trials": [trial]}
        for bad in (True, 1 << 63):
            trial["value"] = bad
            with self.assertRaisesRegex(EngineError, "invalid_engine_response"):
                tuning_report({"report": report}, FILE, PLAN)
        with self.assertRaisesRegex(EngineError, "invalid_engine_response"):
            verified_tuning_report({"status": "draft_split_comparison", "regression": {}, "fresh": {}, "fixture": "hidden"})


@unittest.skipUnless(os.environ.get("ATOMLOOM_TEST_BINARY"), "requires explicit trusted built stock CLI")
class TuningNativeTest(unittest.IsolatedAsyncioTestCase):
    async def test_installed_sync_async_receipt(self):
        binary = Path(os.environ["ATOMLOOM_TEST_BINARY"]).resolve(strict=True)
        sync, async_engine = Engine(binary), AsyncEngine(binary)
        incumbent = ROOT / "incumbent.json"
        reg, fresh = ROOT / "regression.json", ROOT / "fresh.json"
        pins = {"incumbent_sha256": FILE, "incumbent_plan_sha256": PLAN}
        with TemporaryDirectory() as directory:
            p = Path(directory)
            tune = sync.tune_int_literal(ROOT / "request.json", incumbent, **pins)
            self.assertEqual(tune, await async_engine.tune_int_literal(ROOT / "request.json", incumbent, **pins))
            self.assertEqual(tune["report"]["selected"]["value"], 7)
            self.assertEqual(list(p.iterdir()), [])
            candidate, receipt, overlap = (p / n for n in ("candidate", "receipt", "overlap"))
            candidate.write_bytes(tune["candidate"])
            receipt.write_bytes(tune["receipt"])
            receipt_pin = tune["receipt_sha256"]
            self.assertEqual(sha256(receipt.read_bytes()).hexdigest(), receipt_pin)
            args = (receipt, incumbent, candidate, reg, fresh)
            got = await async_engine.verify_int_literal_tuning(*args, receipt_sha256=receipt_pin)
            self.assertEqual(got, sync.verify_int_literal_tuning(*args, receipt_sha256=receipt_pin))
            self.assertEqual([got[name]["improvements"] for name in ("regression", "fresh")], [1, 1])
            request = json.loads((ROOT / "request.json").read_bytes())
            overlap.write_text(json.dumps([{**request["calibration"][0], "case_id": "renamed", "family": "other"}]), encoding="utf-8")
            with self.assertRaisesRegex(EngineError, "conflict"):
                await async_engine.verify_int_literal_tuning(*args[:-1], overlap, receipt_sha256=receipt_pin)
            with self.assertRaisesRegex(EngineError, "conflict"):
                sync.verify_int_literal_tuning(*args, receipt_sha256="0" * 64)
            # Independently author a calibration that selects the upper exact boundary.
            ceiling = 9223372036854775807
            case = request["calibration"][0]
            case["input"] = {"samples": [5, 7, ceiling]}
            case["expected"]["counts"]["good"] = 3
            req = p / "ceiling.json"
            req.write_text(json.dumps(request), encoding="utf-8")
            bound = await async_engine.tune_int_literal(req, incumbent, **pins)
            self.assertEqual(bound["report"]["selected"]["value"], ceiling)
            self.assertEqual(json.loads(bound["receipt"])["value"], ceiling)
            self.assertIn(b"9223372036854775807", bound["candidate"])
