"""Installed SDK checks for bounded exact Hub operation comparison."""
import asyncio
import hashlib
import json
import os
from pathlib import Path
import subprocess
from tempfile import TemporaryDirectory
import unittest
from unittest.mock import patch

from atomloom import (AsyncEngine, Engine, EngineError, HubPackDependency,
                      HubPackOperationCase, HubPackOperationComparison, HubPackRevision)


OP = "local.review.describe_amount@1.0.0"
BEFORE = HubPackRevision(Path("old"), "1" * 64, "2" * 64, (HubPackDependency("dep", "3" * 64),))
AFTER = HubPackRevision("new", "4" * 64, "5" * 64)
HASH = "6" * 64
ARGS = {"expect_cases": HASH, "baseline": BEFORE, "candidate": AFTER}
WIRE = {"schema": 1, "operation": OP, "baseline_plan_sha256": BEFORE.plan_sha256,
        "candidate_plan_sha256": AFTER.plan_sha256, "cases_sha256": HASH,
        "regressions": 1, "improvements": 1,
        "cases": [{"case_index": 0, "baseline": "correct", "candidate": "wrong"},
                  {"case_index": 1, "baseline": "rejected", "candidate": "correct"}]}


def sha(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


class HubPackOperationCompare(unittest.TestCase):
    def error(self, fn, code):
        with self.assertRaises(EngineError) as caught:
            fn()
        err = caught.exception
        self.assertEqual((err.code, err.stage, err.node), (code, "", ""))
        self.assertIsNone(err.__cause__)
        self.assertIsNone(err.__context__)

    def test_exact_sync_async_wire_and_receipt(self):
        path = lambda p: str(Path(p).absolute())
        argv = ["compare-hub-pack-operation", "--profile", "v1", "--operation", OP,
                "--cases", path("cases"), HASH,
                "--baseline", path("old"), BEFORE.manifest_sha256, BEFORE.plan_sha256,
                "--baseline-pack", path("dep"), BEFORE.dependencies[0].manifest_sha256,
                "--candidate", path("new"), AFTER.manifest_sha256, AFTER.plan_sha256]

        def sync(operation=OP, **kwargs):
            return Engine().compare_hub_pack_operation(operation, "cases", **{**ARGS, **kwargs})

        def async_run(operation=OP, **kwargs):
            return asyncio.run(AsyncEngine().compare_hub_pack_operation(operation, "cases", **{**ARGS, **kwargs}))

        for klass, method, run in ((Engine, "_call", sync), (AsyncEngine, "_local_command", async_run)):
            with patch.object(klass, method, return_value=WIRE) as child:
                got = run()
                child.assert_called_once_with(argv, strict_json=True)
            self.assertEqual(got, HubPackOperationComparison(1, OP, BEFORE.plan_sha256, AFTER.plan_sha256,
                             HASH, 1, 1, (HubPackOperationCase(0, "correct", "wrong"),
                                          HubPackOperationCase(1, "rejected", "correct"))))
            for wire in (
                {**WIRE, "schema": True}, {**WIRE, "regressions": True}, {**WIRE, "regressions": 0},
                {**WIRE, "cases_sha256": "0" * 64},
                {**WIRE, "baseline_plan_sha256": AFTER.plan_sha256, "candidate_plan_sha256": BEFORE.plan_sha256},
                {**WIRE, "cases": WIRE["cases"][::-1]}, {**WIRE, "cases": []},
                {**WIRE, "cases": [{"case_index": False, "baseline": "correct", "candidate": "wrong"}]},
                {**WIRE, "cases": [{"case_index": 0, "baseline": "private", "candidate": "wrong"}]},
                {**WIRE, "error": "private"},
            ):
                with patch.object(klass, method, return_value=wire):
                    self.error(run, "invalid_engine_response")
            for error, code in (
                (EngineError("private", stage="private", node="private"), "invalid_engine_response"),
                (EngineError("conflict", stage="private", node="private"), "conflict"),
                (RecursionError("private"), "invalid_engine_response"),
            ):
                with patch.object(klass, method, side_effect=error):
                    self.error(run, code)
            with patch.object(klass, method) as child:
                self.error(lambda: run("bad@01.0.0"), "invalid_input")
                self.error(lambda: run(expect_cases="A" * 64), "invalid_input")
                self.error(lambda: run(baseline=HubPackRevision("old", "a" * 64, "b" * 64, [])), "invalid_input")
                self.error(lambda: run(baseline=HubPackRevision("old", "a" * 64, "b" * 64,
                           (HubPackDependency("old", "c" * 64),))), "invalid_input")
                self.error(lambda: run(baseline=HubPackRevision("old", "a" * 64, "b" * 64,
                           (HubPackDependency("dep", "c" * 64),) * 32)), "limit")
                child.assert_not_called()

    @unittest.skipUnless(os.environ.get("ATOMLOOM_TEST_CLI") and os.environ.get("ATOMLOOM_HUB_COMPARE_EXAMPLES"),
                         "explicit stock CLI and public examples required")
    def test_native_installed(self):
        cli = Path(os.environ["ATOMLOOM_TEST_CLI"]).resolve(strict=True)
        examples = Path(os.environ["ATOMLOOM_HUB_COMPARE_EXAMPLES"])
        target = examples / "hub-pack-review/inspection.pack.json"
        mapper = examples / "pinned-map/mapper.pack.json"
        lookup = mapper.with_name("lookup.pack.json")

        def review(dep):
            raw = subprocess.run([cli, "hub-pack-review", "--profile", "v1", "--target", target, sha(target),
                                  "--pack", mapper, sha(mapper), "--pack", dep, sha(dep)],
                                 check=True, capture_output=True, timeout=15).stdout
            plan = next(op["plan_sha256"] for op in json.loads(raw)["operations"] if op["key"] == OP)
            return HubPackRevision(target, sha(target), plan, (HubPackDependency(mapper, sha(mapper)),
                                                             HubPackDependency(dep, sha(dep))))

        with TemporaryDirectory() as temp:
            tmp = Path(temp)
            cases = tmp / "cases.json"
            cases.write_text(json.dumps([
                {"case_id": "synthetic-x", "input": {"item": {"amount": 9223372036854775807, "swap": 4}},
                 "expected": {"record": {"amount": 9223372036854775807, "origin": "withheld-formula-literal"}}},
                {"case_id": "synthetic-y", "input": {"item": {"amount": -9223372036854775808, "swap": -9223372036854775808}},
                 "expected": {"record": {"amount": -9223372036854775808, "origin": "withheld-formula-literal"}}},
            ]))
            edited = tmp / "edited.pack.json"
            doc = json.loads(lookup.read_bytes())
            only_operation = next(iter(doc["operations"].values()))
            only_operation["steps"][0]["with"]["field"]["value"] = "swap"
            edited.write_text(json.dumps(doc))
            before, after = review(lookup), review(edited)
            kwargs = {"expect_cases": sha(cases), "baseline": before, "candidate": after}
            expected = HubPackOperationComparison(1, OP, before.plan_sha256, after.plan_sha256,
                        sha(cases), 1, 0, (HubPackOperationCase(0, "correct", "wrong"),
                                           HubPackOperationCase(1, "correct", "correct")))
            engine = Engine(cli)
            self.assertEqual(engine.compare_hub_pack_operation(OP, cases, **kwargs), expected)
            self.assertEqual(asyncio.run(AsyncEngine(cli).compare_hub_pack_operation(OP, cases, **kwargs)), expected)
            self.error(lambda: engine.compare_hub_pack_operation(OP, cases,
                       **{**kwargs, "expect_cases": "0" * 64}), "conflict")
            self.assertEqual(sha(cases), kwargs["expect_cases"])


if __name__ == "__main__":
    unittest.main()
