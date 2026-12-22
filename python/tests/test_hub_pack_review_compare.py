"""Installed Hub pack comparison adapter tests with synthetic reviewed packs."""
import asyncio
from dataclasses import FrozenInstanceError
import hashlib
import json
import os
from pathlib import Path
import subprocess
from tempfile import TemporaryDirectory
import unittest
from unittest.mock import patch

from atomloom import AsyncEngine, Engine, EngineError, HubPackReviewComparison, HubPackReviewDelta


PINS = {"expect_baseline": "a" * 64, "expect_candidate": "b" * 64}
WIRE = {
    "schema": 1, "baseline_sha256": PINS["expect_baseline"], "candidate_sha256": PINS["expect_candidate"],
    "target_id_changed": False, "target_manifest_changed": True, "target_requires_changed": False,
    "operations": [{"key": "stock.review.amount@1.0.0", "reasons": ["inputs_changed", "plan_changed"]}],
    "dependencies": [{"key": "stock.dep@1.0.0", "reasons": ["manifest_changed", "requires_changed"]}],
}


def pin(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


class HubPackReviewCompare(unittest.TestCase):
    def check_error(self, code, fn):
        with self.assertRaises(EngineError) as caught:
            fn()
        exc = caught.exception
        self.assertEqual((exc.code, exc.stage, exc.node), (code, "", ""))
        self.assertIsNone(exc.__context__)
        self.assertIsNone(exc.__cause__)

    def test_closed_sync_and_async(self):
        args = ["compare-hub-pack-reviews", "--profile", "v1", "--baseline", str(Path("before").absolute()),
                PINS["expect_baseline"], "--candidate", str(Path("after").absolute()), PINS["expect_candidate"]]

        async def run_async():
            return await AsyncEngine().compare_hub_pack_reviews("before", "after", **PINS)

        for klass, method, run in (
            (Engine, "_call", lambda: Engine().compare_hub_pack_reviews("before", "after", **PINS)),
            (AsyncEngine, "_local_command", lambda: asyncio.run(run_async())),
        ):
            with patch.object(klass, method, return_value=WIRE) as child:
                report = run()
                child.assert_called_once_with(args, strict_json=True)
            self.assertIsInstance(report, HubPackReviewComparison)
            self.assertEqual(report.operations, (HubPackReviewDelta("stock.review.amount@1.0.0",
                             ("inputs_changed", "plan_changed")),))
            with self.assertRaises(FrozenInstanceError):
                report.schema = 2
            ops = WIRE["operations"]
            variants = [
                {**WIRE, "schema": True}, {**WIRE, "candidate_sha256": "z" * 64},
                {**WIRE, "target_id_changed": 0}, {**WIRE, "extra": "secret"},
                {**WIRE, "operations": ops * 2}, {**WIRE, "operations": None},
                {**WIRE, "dependencies": [{"key": "a@1.0.0", "reasons": ["plan_changed"]}]},
                {**WIRE, "operations": [{"key": "z@1.0.0", "reasons": ["removed"]}, *ops]},
            ]
            for key, reasons in (
                ("a@01.0.0", ["added"]), ("a@1.0.0", ["added", "plan_changed"]),
                ("a@1.0.0", ["plan_changed", "inputs_changed"]), ("a@1.0.0", ["plan_changed"] * 2),
                ("a@1.0.0", [[]]), ("a@1.0.0", ["unknown-secret"]),
            ):
                variants.append({**WIRE, "operations": [{"key": key, "reasons": reasons}]})
            for bad in variants:
                with patch.object(klass, method, return_value=bad):
                    self.check_error("invalid_engine_response", run)
            for code, safe in (("conflict", "conflict"), ("private", "invalid_engine_response")):
                with patch.object(klass, method, side_effect=EngineError(code, stage="private", node="private")):
                    self.check_error(safe, run)
            with patch.object(klass, method, side_effect=RecursionError("private")):
                self.check_error("invalid_engine_response", run)

    def test_bad_local_args_never_call_child(self):
        async def run_async(path, pins):
            return await AsyncEngine().compare_hub_pack_reviews(path, "after", **pins)

        for path, pins in (("bad\0path", PINS), (None, PINS),
                           ("before", {**PINS, "expect_candidate": "A" * 64})):
            with patch.object(Engine, "_call") as sync, patch.object(AsyncEngine, "_local_command") as arun:
                self.check_error("invalid_input", lambda: Engine().compare_hub_pack_reviews(path, "after", **pins))
                self.check_error("invalid_input", lambda: asyncio.run(run_async(path, pins)))
                sync.assert_not_called()
                arun.assert_not_called()

    @unittest.skipUnless(os.environ.get("ATOMLOOM_TEST_CLI") and os.environ.get("ATOMLOOM_HUB_COMPARE_EXAMPLES"),
                         "explicit stock CLI and public examples required")
    def test_native_installed(self):
        cli = Path(os.environ["ATOMLOOM_TEST_CLI"]).resolve(strict=True)
        examples = Path(os.environ["ATOMLOOM_HUB_COMPARE_EXAMPLES"])
        fixture = examples / "hub-pack-review/inspection.pack.json"
        deps = [examples / "pinned-map" / f"{base}.pack.json" for base in ("mapper", "lookup")]

        def review(src, target, dependencies):
            target.write_bytes(subprocess.run([str(cli), "hub-pack-review", "--profile", "v1", "--target",
                               str(src), pin(src), *(p for dep in dependencies
                               for p in ("--pack", str(dep), pin(dep)))],
                               check=True, capture_output=True, timeout=15).stdout)

        with TemporaryDirectory() as tmp:
            root = Path(tmp)
            before, after = root / "before.review", root / "after.review"
            source, lookup = root / "changed.pack", root / "lookup.pack"
            orig = json.loads(fixture.read_bytes())
            name = "local.review.describe_amount@1.0.0"
            orig["operations"][name]["steps"][1]["with"]["value"]["value"] = "must-not-escape"
            source.write_text(json.dumps(orig))
            lookup.write_bytes(deps[1].read_bytes() + b"\n")
            review(fixture, before, deps)
            review(source, after, [deps[0], lookup])
            pins = {"expect_baseline": pin(before), "expect_candidate": pin(after)}
            expected = HubPackReviewComparison(1, pin(before), pin(after), False, True, False,
                         (HubPackReviewDelta(name, ("plan_changed",)),),
                         (HubPackReviewDelta("local.lookup@1.0.0", ("manifest_changed",)),))
            sync, async_sdk = Engine(cli), AsyncEngine(cli)
            self.assertEqual(sync.compare_hub_pack_reviews(before, after, **pins), expected)
            self.assertEqual(asyncio.run(async_sdk.compare_hub_pack_reviews(before, after, **pins)), expected)
            identity = sync.compare_hub_pack_reviews(before, before, expect_baseline=pin(before),
                                                    expect_candidate=pin(before))
            self.assertEqual(identity, HubPackReviewComparison(1, pin(before), pin(before), False, False, False, (), ()))
            self.check_error("conflict", lambda: sync.compare_hub_pack_reviews(before, after, **PINS))
            self.assertEqual((pin(before), pin(after)), (pins["expect_baseline"], pins["expect_candidate"]))


if __name__ == "__main__":
    unittest.main()
