import asyncio
from dataclasses import FrozenInstanceError
from hashlib import sha256
import json
import os
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest.mock import patch

from atomloom import AsyncEngine, Engine, EngineError, DraftSplitReport, verify_draft_split_receipt


KNOWN = "ca5ad5a28cb31ebc0da23329118882d0b33c9befff8665cbf543a67cdcaf2bbb"
HINDSIGHT = "e3dfa5eca90b073ffc542d6a76e190d10dcd642d3bceb32e916739dbb45b83ee"
STUDIO = "e974bbbcd0e09802d1a82c9e958a3073e713025f34a99ba30992ebac8dd49e29"
FILES = {
    "contract.json": "a194a1cd15df78858aa5eab70ff6c9a81cc051a0c1d379923120a1daf924bda6",
    "known.loom": "033d3a1ad59588db2d950e022d3396c9150130be92afada80381a47f2a42c7ba",
    "hindsight.loom": "da71b90496f947e872f0413ff1044f12ad7d330633d971537fdf5c6a4138609e",
    "development.json": "cf1c71e77c5f5d621498af880713c0a4947d641a54a097da8ba393987dca5008",
    "holdout.json": "2d9412bb2f699b5f39bc4fddc4b494f8454095e3c137c5d341f341e0f07a1bea",
}


def sha(raw):
    return sha256(raw).hexdigest()


def encode(doc):
    return (json.dumps(doc, separators=(",", ":")) + "\n").encode()


def example():
    def s(pin, correct, wrong):
        return dict(status="draft", plan_hash=pin, static_steps=1, correct=correct, wrong=wrong, failed=0)

    return dict(
        status="draft_split_comparison",
        regression=dict(status="draft_comparison", cases=2, incumbent=s(KNOWN, 2, 0),
                        candidate=s(HINDSIGHT, 1, 1), output_disagreements=1,
                        execution_disagreements=0, regressions=1, improvements=0),
        fresh=dict(status="draft_comparison", cases=1, incumbent=s(KNOWN, 1, 0),
                   candidate=s(HINDSIGHT, 1, 0), output_disagreements=0,
                   execution_disagreements=0, regressions=0, improvements=0),
    )


class DraftSplitReceiptTest(unittest.TestCase):
    def test_offline_strict_bytes_and_no_io(self):
        raw = encode(example())

        def verify(wire, **overrides):
            pins = dict(expect_receipt=sha(wire), expect_incumbent=KNOWN, expect_candidate=HINDSIGHT)
            return verify_draft_split_receipt(wire, **(pins | overrides))

        with patch("subprocess.Popen", side_effect=AssertionError("spawned")), patch(
            "builtins.open", side_effect=AssertionError("opened file"),
        ):
            got = verify(raw)
            self.assertIs(got.receipt, raw)
            self.assertEqual(got, DraftSplitReport(got.regression, got.fresh))
            self.assertNotIn("receipt=", repr(got))
            with self.assertRaises(FrozenInstanceError):
                got.receipt = None
            with self.assertRaisesRegex(EngineError, "^AtomLoom: conflict$"):
                verify(raw + b" ", expect_receipt=sha(raw))
            with self.assertRaisesRegex(EngineError, "^AtomLoom: invalid_input$"):
                verify(raw, expect_candidate=KNOWN)
            swapped = example()
            swapped = dict(reversed(tuple(swapped.items())))
            forged_count = example()
            forged_count["fresh"]["improvements"] = 1
            for malformed in (
                raw[:-1], raw.replace(b'"cases":2', b'"cases":2,"cases":2', 1),
                raw.replace(b'"cases":2', b'"cases": 2', 1), encode(swapped), encode(forged_count),
                encode(example() | {"winner":1}),
            ):
                with self.assertRaisesRegex(EngineError, "^AtomLoom: invalid_input$"):
                    verify(malformed)
            with self.assertRaisesRegex(EngineError, "^AtomLoom: limit$"):
                verify(b"x" * 4097)

    @unittest.skipUnless(os.name=="posix", "bounded synchronous local transport")
    def test_native_studio_receipt_parity(self):
        binary = os.getenv("ATOMLOOM_SPLIT_RECEIPT_TEST_BIN")
        fixture = os.getenv("ATOMLOOM_SPLIT_RECEIPT_TEST_FIXTURE")
        if not binary or not fixture:
            self.skipTest("supply stock CLI and the vintage-lookahead example")
        binary = str(Path(binary).resolve(strict=True))
        paths = tuple(Path(fixture).resolve(strict=True)/name for name in FILES)
        for path, pin in zip(paths, FILES.values()):
            self.assertEqual(sha(path.read_bytes()), pin)
        argv = (binary,"compare-drafts-split",*paths,"--expect-incumbent",KNOWN,
                "--expect-candidate",HINDSIGHT,"--expect-contract",FILES["contract.json"],
                "--expect-regression",FILES["development.json"],"--expect-fresh",FILES["holdout.json"])
        with tempfile.TemporaryDirectory() as work:
            direct = subprocess.run(argv,cwd=work,stdin=subprocess.DEVNULL,capture_output=True,timeout=10)
        self.assertEqual(direct.returncode,0,direct.stderr)
        self.assertEqual(sha(direct.stdout),STUDIO)
        pins = dict(expect_incumbent=KNOWN,expect_candidate=HINDSIGHT,expect_contract=FILES["contract.json"],
                    expect_regression=FILES["development.json"],expect_fresh=FILES["holdout.json"])
        for engine in (Engine(binary), AsyncEngine(binary,parallelism=1)):
            result = engine.compare_drafts_split(*paths, **pins)
            got = asyncio.run(result) if asyncio.iscoroutine(result) else result
            self.assertEqual(got.receipt,direct.stdout)
            self.assertEqual((got.regression.incumbent.correct,got.regression.candidate.correct,
                              got.fresh.incumbent.correct,got.fresh.candidate.correct),(3,1,2,1))
            offline = verify_draft_split_receipt(got.receipt,expect_receipt=STUDIO,
                                                 expect_incumbent=KNOWN,expect_candidate=HINDSIGHT)
            self.assertEqual(offline,got)


if __name__ == "__main__":
    unittest.main()
