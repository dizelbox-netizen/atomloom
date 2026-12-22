"""Closed installed SDK receipt and a real pinned native holdout fixture."""
import asyncio
from dataclasses import FrozenInstanceError
from hashlib import sha256
import json
import os
from pathlib import Path
import subprocess
from tempfile import TemporaryDirectory
import unittest
from unittest.mock import patch

from atomloom import AsyncEngine, Engine, EngineError, ScoredHoldoutGroupsReport

PIN = "a" * 64
WIRE = {"schema": 1, "status": "not_passed", "plan_sha256": "b" * 64, "scorer_plan_sha256": "c" * 64,
        "artifact_sha256": PIN, "holdout_sha256": "d" * 64, "cases": 6, "groups": 2,
        "failing_groups": 1, "pooled_passed": True}


def digest(path):
    return sha256(path.read_bytes()).hexdigest()


class ScoredHoldoutGroups(unittest.TestCase):
    def require_error(self, fn, code):
        with self.assertRaises(EngineError) as raised:
            fn()
        exc = raised.exception
        self.assertEqual((exc.code, exc.stage, exc.node), (code, "", ""))
        self.assertIsNone(exc.__context__)
        self.assertIsNone(exc.__cause__)

    def test_closed_receipt_and_local_argv_both_engines(self):
        expected = ["scored-experiment-verify-groups", str(Path("old.json").absolute()), PIN,
                    str(Path("fresh.json").absolute())]

        def sync(artifact="old.json", pin=PIN):
            return Engine().verify_scored_holdout_groups(artifact, Path("fresh.json"), expect_artifact=pin)

        def asynchronous(artifact="old.json", pin=PIN):
            return asyncio.run(AsyncEngine().verify_scored_holdout_groups(artifact, Path("fresh.json"),
                                                                         expect_artifact=pin))

        for kind, method, run in ((Engine, "_call", sync), (AsyncEngine, "_local_command", asynchronous)):
            with patch.object(kind, method, return_value=WIRE) as child:
                row = run()
                child.assert_called_once_with(expected, strict_json=True)
            self.assertEqual(row, ScoredHoldoutGroupsReport(1, "not_passed", "b"*64, "c"*64,
                             PIN, "d"*64, 6, 2, 1, True))
            with self.assertRaises(FrozenInstanceError):
                row.cases = 2
            with patch.object(kind, method) as child:
                self.require_error(lambda: run(pin="A"*64), "invalid_input")
                self.require_error(lambda: run(artifact="private\0case"), "invalid_input")
                child.assert_not_called()
            malformed = (
                {"schema": True}, {"status": "private"}, {"cases": 3}, {"cases": 65},
                {"groups": 4}, {"groups": True}, {"failing_groups": -1},
                {"failing_groups": 2}, {"failing_groups": 0, "pooled_passed": False},
                {"status": "passed", "failing_groups": 1}, {"status": "not_passed", "failing_groups": 0},
                {"artifact_sha256": "e"*64}, {"holdout_sha256": "private"}, {"pooled_passed": 1},
                {"row_names": ["private"]},
            )
            for changes in malformed:
                with patch.object(kind, method, return_value={**WIRE, **changes}):
                    self.require_error(run, "invalid_engine_response")
            for error, safe in ((EngineError("conflict", stage="private", node="private"), "conflict"),
                                (EngineError("private", stage="private", node="private"), "invalid_engine_response"),
                                (RecursionError("private"), "invalid_engine_response")):
                with patch.object(kind, method, side_effect=error):
                    self.require_error(run, safe)

    @unittest.skipUnless(os.environ.get("ATOMLOOM_TEST_CLI") and os.environ.get("ATOMLOOM_SCORED_EXAMPLE"),
                         "explicit built native CLI and public synthetic fixtures required")
    def test_installed_frozen_native_groups(self):
        cli = Path(os.environ["ATOMLOOM_TEST_CLI"]).resolve(strict=True)
        fixture = Path(os.environ["ATOMLOOM_SCORED_EXAMPLE"]).resolve(strict=True)
        spec = json.loads((fixture/"spec.json").read_bytes())
        validation, scorer = fixture/"validation.json", fixture/"scorer.loom.json"
        options = []
        for name in ("conservative", "restrictive"):
            f = fixture / (name + ".loom.json")
            options += ["--candidate", name, f, digest(f)]
        engine, async_engine = Engine(cli), AsyncEngine(cli)
        with TemporaryDirectory() as temp:
            root = Path(temp)
            for ix, (mode, expect, floor_failures) in enumerate((
                ("balanced", "passed", 0), ("underrepresented", "not_passed", 1), ("small", "", -1),
            )):
                data = [(9, True), (3, False), (8, True), (3, False),
                        (3, True) if ix == 1 else (8, False), (8, False)]
                if mode == "small":
                    data.pop()
                holdout = root / (mode + ".holdout.json")
                holdout.write_text(json.dumps({"schema": 1, "dataset": spec["dataset"], "revision": spec["revision"],
                    "split": "holdout", "cases": [{"id": f"private-case-{i}", "group": f"private-group-{int(i >= 4)}",
                     "as_of_unix": 100+i, "input": {"serial": 5000+i, "heat": n, "gradient": 7},
                     "expected": {"alert": label}} for i, (n, label) in enumerate(data)]}))
                spec_file, artifact = root/(mode+".spec.json"), root/(mode+".artifact.json")
                spec_file.write_text(json.dumps({**spec, "holdout_sha256": digest(holdout)}))
                selected = subprocess.run([cli, "scored-experiment-select", spec_file, validation, "--scorer",
                                          scorer, *options, "--out", artifact], check=True, capture_output=True, timeout=15)
                metadata = json.loads(selected.stdout)
                pin = metadata["artifact_sha256"]
                self.assertEqual(pin, digest(artifact))
                query = lambda: engine.verify_scored_holdout_groups(artifact, holdout, expect_artifact=pin)
                if mode == "small":
                    self.require_error(query, "invalid_input")
                    continue
                actual = query()
                self.assertEqual(actual, asyncio.run(async_engine.verify_scored_holdout_groups(
                    artifact, holdout, expect_artifact=pin)))
                self.assertEqual((actual.status, actual.cases, actual.groups, actual.failing_groups, actual.pooled_passed,
                                  actual.artifact_sha256, actual.holdout_sha256), (expect, 6, 2, floor_failures, True, pin, digest(holdout)))
                self.assertNotIn("private", repr(actual))
                self.require_error(lambda: engine.verify_scored_holdout_groups(
                    artifact, root/"does-not-exist.json", expect_artifact="0"*64), "conflict")
                stale = root/"repinned-unavailable.json"
                stale.write_bytes(holdout.read_bytes()+b" ")
                self.require_error(lambda: engine.verify_scored_holdout_groups(
                    artifact, stale, expect_artifact=pin), "conflict")


if __name__ == "__main__":
    unittest.main()
