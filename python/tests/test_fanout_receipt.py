import hashlib
import json
import os
import subprocess
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

from atomloom import Engine, EngineError

ROOT = Path(__file__).resolve().parents[2]
BINARY = os.getenv("ATOMLOOM_TEST_BINARY")
ARTIFACT_PIN, RECEIPT_PIN, PLAN_PIN, HOLDOUT_PIN = (digit * 64 for digit in "1ab2")
REPORT = {
    "schema": 1,
    "artifact_sha256": ARTIFACT_PIN,
    "receipt_sha256": RECEIPT_PIN,
    "plan_sha256": PLAN_PIN,
    "holdout_sha256": HOLDOUT_PIN,
    "cases": 4,
    "correct": 4,
}


def pin(raw):
    return hashlib.sha256(raw).hexdigest()


def different(value):
    return ("1" if value[0] == "0" else "0") + value[1:]


class FanoutReceiptSDKTest(unittest.TestCase):
    def test_fixed_read_only_argv_and_preflight(self):
        engine = Engine()
        artifact, receipt = Path("--artifact"), Path("receipt with spaces")
        with patch.object(engine, "_call", return_value=REPORT) as call:
            self.assertEqual(engine.verify_fanout_receipt(
                artifact, receipt, artifact_sha256=ARTIFACT_PIN, receipt_sha256=RECEIPT_PIN,
            ), REPORT)
            call.assert_called_once_with([
                "verify-fanout-receipt", str(artifact.absolute()), ARTIFACT_PIN,
                str(receipt.absolute()), RECEIPT_PIN,
            ], strict_json=True)
        with patch.object(engine, "_call") as call:
            for a, b, r in (
                ("A" * 64, RECEIPT_PIN, receipt), (ARTIFACT_PIN, RECEIPT_PIN + "\n", receipt),
                (ARTIFACT_PIN, RECEIPT_PIN, "bad\0"), (ARTIFACT_PIN, True, receipt),
            ):
                with self.assertRaisesRegex(EngineError, "invalid_input"):
                    engine.verify_fanout_receipt(artifact, r, artifact_sha256=a, receipt_sha256=b)
            call.assert_not_called()

    def test_report_is_exact_typed_and_all_pass(self):
        engine = Engine()
        for invalid in (
            None, dict(REPORT, schema=True), dict(REPORT, schema=2),
            dict(REPORT, plan_sha256="A" * 64), dict(REPORT, holdout_sha256=""),
            dict(REPORT, artifact_sha256=RECEIPT_PIN), dict(REPORT, receipt_sha256=ARTIFACT_PIN),
            dict(REPORT, cases=True), dict(REPORT, correct=4.0), dict(REPORT, correct=3),
            dict(REPORT, cases=25, correct=25), dict(REPORT, cases=1, correct=1),
            dict(REPORT, canonical="not to be exposed"), dict(REPORT, job={"approved": True}),
        ):
            with self.subTest(invalid=invalid), patch.object(engine, "_call", return_value=invalid):
                with self.assertRaisesRegex(EngineError, "invalid_engine_response"):
                    engine.verify_fanout_receipt("artifact", "receipt", artifact_sha256=ARTIFACT_PIN,
                                                 receipt_sha256=RECEIPT_PIN)
        with patch.object(engine, "_call", side_effect=EngineError("conflict", stage="private", node="private")):
            with self.assertRaises(EngineError) as caught:
                engine.verify_fanout_receipt("artifact", "receipt", artifact_sha256=ARTIFACT_PIN,
                                             receipt_sha256=RECEIPT_PIN)
        self.assertEqual((caught.exception.code, caught.exception.stage, caught.exception.node),
                         ("conflict", "", ""))

    @unittest.skipUnless(BINARY, "build the Go binary and set ATOMLOOM_TEST_BINARY")
    def test_pinned_receipt_is_read_without_holdout_or_writes(self):
        fixture = ROOT / "examples" / "typed-fanout-synthesis"
        engine = Engine(BINARY)
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            artifact = root / "artifact.json"
            receipt = root / "receipt.json"
            holdout = root / "holdout.json"
            holdout_raw = (fixture / "holdout.json").read_bytes()
            holdout.write_bytes(holdout_raw)
            draft = engine.synthesize_fanout(fixture / "goal.json", fixture / "train.json",
                                              fixture / "validation.json", out=artifact)
            artifact_raw = artifact.read_bytes()
            artifact_pin = pin(artifact_raw)
            self.assertEqual(artifact_pin, draft["artifact_sha256"])
            made = subprocess.run([
                BINARY, "verify-fanout", str(artifact), artifact_pin, str(holdout),
                "--receipt-out", str(receipt),
            ], check=True, capture_output=True, timeout=15)
            recorded = json.loads(made.stdout)
            self.assertTrue(recorded["passed"])
            receipt_raw = receipt.read_bytes()
            receipt_pin = pin(receipt_raw)
            self.assertEqual(recorded["receipt_sha256"], receipt_pin)
            holdout.unlink()
            self.assertEqual(engine.verify_fanout_receipt(
                artifact, receipt, artifact_sha256=artifact_pin, receipt_sha256=receipt_pin,
            ), {
                "schema": 1, "artifact_sha256": artifact_pin, "receipt_sha256": receipt_pin,
                "plan_sha256": draft["plan_sha256"], "holdout_sha256": pin(holdout_raw),
                "cases": 4, "correct": 4,
            })
            for ap, rp in ((different(artifact_pin), receipt_pin), (artifact_pin, different(receipt_pin))):
                with self.assertRaisesRegex(EngineError, "conflict"):
                    engine.verify_fanout_receipt(artifact, receipt, artifact_sha256=ap, receipt_sha256=rp)
            mutated = receipt_raw + b"\n"
            receipt.write_bytes(mutated)
            with self.assertRaisesRegex(EngineError, "conflict"):
                engine.verify_fanout_receipt(artifact, receipt, artifact_sha256=artifact_pin,
                                             receipt_sha256=receipt_pin)
            with self.assertRaisesRegex(EngineError, "invalid_input"):
                engine.verify_fanout_receipt(artifact, receipt, artifact_sha256=artifact_pin,
                                             receipt_sha256=pin(mutated))
            self.assertEqual(receipt.read_bytes(), mutated)
            self.assertEqual(artifact.read_bytes(), artifact_raw)
            self.assertEqual({p.name for p in root.iterdir()}, {"artifact.json", "receipt.json"})
