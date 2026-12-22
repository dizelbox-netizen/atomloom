import json
import os
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

from atomloom import Engine, EngineError

ROOT = Path(__file__).resolve().parents[2]
BINARY = os.getenv("ATOMLOOM_TEST_BINARY")
REVIEW_PIN = "5969bb8c93ba3779e111c41fda46cb5513fa57b5523d236755c77dfd716c5639"
REPORT = {
    "status": "review_checked",
    "plan_sha256": "11f90d463b86ee3e0b69e18cfa31fb762ba0fbae424ea056fbeb946a63550914",
    "review_sha256": REVIEW_PIN,
    "case_count": 3,
}


class LocalHandoffTest(unittest.TestCase):
    def test_fixed_argv_and_preflight_validation(self):
        engine = Engine()
        contract, candidate, oracle, job, review = map(
            Path, ("--contract", "candidate data", "oracle", "job", "review"),
        )
        with patch.object(engine, "_call", return_value=REPORT) as call:
            self.assertEqual(
                engine.verify_local_handoff(contract, candidate, oracle, job, review=review, sha256=REVIEW_PIN),
                REPORT,
            )
            call.assert_called_once_with([
                "verify-local-handoff", str(contract.absolute()), str(candidate.absolute()),
                str(oracle.absolute()), str(job.absolute()), "--review", str(review.absolute()),
                "--sha256", REVIEW_PIN,
            ], strict_json=True)
        for file, pin in (("review", "A" * 64), ("review", "0" * 64 + "\n"), ("", REVIEW_PIN), ("bad\0", REVIEW_PIN)):
            with self.subTest(file=file, pin=pin), patch.object(engine, "_call") as call:
                with self.assertRaises(EngineError) as cm:
                    engine.verify_local_handoff(contract, candidate, oracle, job, review=file, sha256=pin)
                self.assertEqual(cm.exception.code, "invalid_input")
                call.assert_not_called()

    def test_inconsistent_or_extended_metadata_is_rejected(self):
        bad = (
            None,
            dict(REPORT, status="approved"),
            dict(REPORT, plan_sha256="A" * 64),
            dict(REPORT, review_sha256="0" * 64),
            dict(REPORT, case_count=True),
            dict(REPORT, case_count=3.0),
            dict(REPORT, case_count=0),
            dict(REPORT, case_count=65),
            dict(REPORT, job={"inputs": {"private": True}}),
        )
        for invalid in bad:
            with self.subTest(invalid=invalid), patch.object(Engine, "_call", return_value=invalid):
                with self.assertRaises(EngineError) as cm:
                    Engine().verify_local_handoff("contract", "candidate", "oracle", "job",
                                                  review="review", sha256=REVIEW_PIN)
                self.assertEqual(cm.exception.code, "invalid_engine_response")

    @unittest.skipUnless(BINARY, "build the Go binary and set ATOMLOOM_TEST_BINARY")
    def test_native_public_fixture_verifies_without_enqueuing(self):
        fixture = ROOT / "examples" / "evaluated-worker-handoff"
        contract, oracle, review = (fixture / filename for filename in ("goal.json", "oracle.json", "native-review.json"))
        candidate = ROOT / "examples" / "new-open-items" / "flow.loom.json"
        inputs = json.loads((fixture / "job.json").read_bytes())["input"]
        engine = Engine(BINARY)
        with tempfile.TemporaryDirectory() as tmp:
            directory = Path(tmp)
            job = directory / "approved-job.json"
            job.write_text(json.dumps({
                "schema": 1, "id": "approved-b", "max_attempts": 2,
                "formula": json.loads(candidate.read_bytes()), "inputs": inputs,
            }, sort_keys=True, separators=(",", ":")) + "\n", encoding="utf-8")
            before = job.read_bytes()
            self.assertEqual(
                engine.verify_local_handoff(contract, candidate, oracle, job, review=review, sha256=REVIEW_PIN),
                REPORT,
            )
            self.assertEqual(job.read_bytes(), before)
            self.assertEqual(tuple(directory.iterdir()), (job,))
            with self.assertRaises(EngineError) as cm:
                engine.verify_local_handoff(contract, candidate, oracle, job, review=review, sha256="0" * 64)
            self.assertEqual(cm.exception.code, "conflict")
            job.write_bytes(before + b"\n")
            with self.assertRaises(EngineError) as cm:
                engine.verify_local_handoff(contract, candidate, oracle, job, review=review, sha256=REVIEW_PIN)
            self.assertEqual(cm.exception.code, "conflict")
            self.assertEqual(job.read_bytes(), before + b"\n")
            self.assertEqual(tuple(directory.iterdir()), (job,))
