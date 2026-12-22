from hashlib import sha256
import json
import os
import subprocess
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

from atomloom import AsyncEngine, Engine, EngineError, LockedAppRevision

ROOT = Path(__file__).resolve().parents[2]
BINARY = os.getenv("ATOMLOOM_TEST_BINARY")
LOOKUP_PIN = "63bb081c796227b39fcda254a9918b53a86e1eeb3866224970a30c5eb817af7e"
MAPPER_PIN = "9d88e9c3162549f85ecc313186bf43fb470e5d6ab8f1a621bb44defd232f77fd"


class AppReplayTest(unittest.TestCase):
    def test_fixed_replay_argv_preserves_lock_and_pack_order(self):
        engine = Engine("atomloom-test")
        manifest, suite, lock, first, second = map(
            Path, ("--app.json", "review suite.json", "previous lock.json", "--first", "second pack"),
        )
        pins = [(first, LOOKUP_PIN), (second, MAPPER_PIN)]
        report = {"passed": False, "cases": 3, "mismatches": [2]}
        with patch.object(engine, "_call", return_value=report) as call:
            self.assertEqual(engine.replay_app(manifest, suite, pinned_packs=pins, lock=lock), report)
            call.assert_called_once_with([
                "replay-app", str(manifest.absolute()), str(suite.absolute()), "--lock",
                str(lock.absolute()), "--pinned-pack", str(first.absolute()), LOOKUP_PIN,
                "--pinned-pack", str(second.absolute()), MAPPER_PIN,
            ], strict_json=True)
        with patch.object(engine, "_call") as call:
            for arguments, kwargs in (
                (("app", ""), {}),
                (("app", "suite"), {"lock": "bad\0path"}),
                (("app", "suite"), {"pinned_packs": [(first, "invalid")]}),
            ):
                with self.assertRaises(EngineError) as cm:
                    engine.replay_app(*arguments, **kwargs)
                self.assertEqual(cm.exception.code, "invalid_input")
            call.assert_not_called()

    def test_verify_lock_fixed_argv_and_order(self):
        engine = Engine()
        manifest, lock, first, second = map(Path, ("--app.json", "prior lock.json", "--first", "second"))
        pins = [(first, LOOKUP_PIN), (second, MAPPER_PIN)]
        report = {"status": "changed", "changed": ["manifest", "operations"]}
        with patch.object(engine, "_call", return_value=report) as call:
            self.assertEqual(engine.verify_app_lock(manifest, lock, pinned_packs=pins), report)
            call.assert_called_once_with([
                "verify-app-lock", str(manifest.absolute()), "--lock", str(lock.absolute()),
                "--pinned-pack", str(first.absolute()), LOOKUP_PIN,
                "--pinned-pack", str(second.absolute()), MAPPER_PIN,
            ], strict_json=True)
        for arguments, kwargs in (
            (("app", "bad\0lock"), {}),
            (("app", "lock"), {"pinned_packs": [(first, "invalid")]}),
        ):
            with patch.object(engine, "_call") as call, self.assertRaises(EngineError) as cm:
                engine.verify_app_lock(*arguments, **kwargs)
            self.assertEqual(cm.exception.code, "invalid_input")
            call.assert_not_called()

    def test_invalid_lock_comparison_fails_closed(self):
        cases = [
            None, [],
            {"status": "invalid", "changed": []},
            {"status": "changed", "changed": []},
            {"status": "unchanged", "changed": ["routes"]},
            {"status": "changed", "changed": ["routes", "manifest"]},
            {"status": "changed", "changed": ["packs", "packs"]},
            {"status": "changed", "changed": ["unknown"]},
            {"status": "changed", "changed": "manifest"},
            {"status": "changed", "changed": [True]},
            {"status": "unchanged", "changed": [], "manifest": "private app bytes"},
        ]
        engine = Engine()
        for invalid in cases:
            with self.subTest(invalid=invalid), patch.object(engine, "_call", return_value=invalid):
                with self.assertRaises(EngineError) as cm:
                    engine.verify_app_lock("manifest", "lock")
                self.assertEqual(cm.exception.code, "invalid_engine_response")

    def test_invalid_replay_report_fails_closed(self):
        base = {"passed": False, "cases": 3, "mismatches": [1, 2]}
        cases = [
            None, [], dict(base, passed=True), dict(base, passed=0),
            dict(base, cases=True), dict(base, cases=0), dict(base, cases=33),
            dict(base, mismatches="2"), dict(base, mismatches=[True]),
            dict(base, mismatches=[2, 2]), dict(base, mismatches=[2, 1]),
            dict(base, mismatches=[4]), dict(base, expected_payload={}),
        ]
        engine = Engine()
        for invalid in cases:
            with self.subTest(invalid=invalid), patch.object(engine, "_call", return_value=invalid):
                with self.assertRaises(EngineError) as cm:
                    engine.replay_app("manifest", "suite")
                self.assertEqual(cm.exception.code, "invalid_engine_response")

    @unittest.skipUnless(BINARY, "build the Go binary and set ATOMLOOM_TEST_BINARY")
    def test_real_pinned_workbench_lock_and_replay(self):
        engine = Engine(BINARY)
        examples = ROOT / "examples"
        app = examples / "pinned-workbench"
        manifest, suite = app / "app.json", app / "replay.json"
        pins = [
            (examples / "pinned-map" / "lookup.pack.json", LOOKUP_PIN),
            (examples / "pinned-map" / "mapper.pack.json", MAPPER_PIN),
        ]
        pin_args = [part for path, pin in pins for part in ("--pinned-pack", str(path), pin)]
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            lock = root / "app.lock.json"
            lock.write_bytes(subprocess.run(
                [BINARY, "app-lock", str(manifest), *pin_args], check=True, capture_output=True, timeout=10,
            ).stdout)
            saved_lock = lock.read_bytes()
            self.assertEqual(engine.verify_app_lock(manifest, lock, pinned_packs=pins),
                             {"status": "unchanged", "changed": []})
            self.assertEqual(engine.replay_app(manifest, suite, pinned_packs=pins, lock=lock),
                             {"passed": True, "cases": 3, "mismatches": []})
            self.assertEqual(engine.replay_app(manifest, suite, pinned_packs=pins),
                             {"passed": True, "cases": 3, "mismatches": []})

            changed_suite = root / "changed suite.json"
            replay = json.loads(suite.read_bytes())
            replay["cases"][0]["expected"][0]["value"]["amount"] -= 1
            changed_suite.write_text(json.dumps(replay), encoding="utf-8")
            self.assertEqual(engine.replay_app(manifest, changed_suite, pinned_packs=pins, lock=lock),
                             {"passed": False, "cases": 3, "mismatches": [1]})

            changed_manifest = root / "manifest.json"
            changed_manifest.write_bytes(manifest.read_bytes() + b"\n")
            self.assertEqual(engine.verify_app_lock(changed_manifest, lock, pinned_packs=pins),
                             {"status": "changed", "changed": ["manifest"]})
            self.assertEqual(lock.read_bytes(), saved_lock)
            with self.assertRaises(EngineError) as cm:
                engine.verify_app_lock(manifest, lock, pinned_packs=[(pins[0][0], "0" * 64), pins[1]])
            self.assertEqual(cm.exception.code, "conflict")
            for path, rejected_pins in ((changed_manifest, pins), (manifest, [(pins[0][0], "0" * 64), pins[1]])):
                with self.subTest(path=path), self.assertRaises(EngineError) as cm:
                    engine.replay_app(path, suite, pinned_packs=rejected_pins, lock=lock)
                self.assertEqual(cm.exception.code, "conflict")

class AppContractComparisonTest(unittest.IsolatedAsyncioTestCase):
    async def test_exact_argv_and_no_diagnostic_leak(self):
        baseline = LockedAppRevision("before manifest", "before lock", "a" * 64,
                                     [("dep1", LOOKUP_PIN), ("dep2", MAPPER_PIN)])
        candidate = LockedAppRevision("after manifest", "after lock", "b" * 64, [("other", MAPPER_PIN)])
        expected = {
            "schema": 1, "status": "changed", "baseline_lock_sha256": baseline.lock_sha256,
            "candidate_lock_sha256": candidate.lock_sha256, "structural_changed": False,
            "shared_route_plan_changed": True,
            "routes": [{"method": "POST", "path": "/route", "reasons": ["plan_changed"]}],
        }
        argv = [
            "compare-app-contracts", "--baseline", str(Path(baseline.manifest).absolute()),
            str(Path(baseline.lock).absolute()), baseline.lock_sha256,
            "--candidate", str(Path(candidate.manifest).absolute()), str(Path(candidate.lock).absolute()),
            candidate.lock_sha256, "--baseline-pack", str(Path("dep1").absolute()), LOOKUP_PIN,
            "--baseline-pack", str(Path("dep2").absolute()), MAPPER_PIN,
            "--candidate-pack", str(Path("other").absolute()), MAPPER_PIN,
        ]
        for client, method in ((Engine("unused"), "_call"), (AsyncEngine("unused"), "_local_command")):
            async def compare(after=candidate):
                result = client.compare_app_contracts(baseline, after)
                return await result if isinstance(client, AsyncEngine) else result

            with patch.object(client, method, return_value=expected) as child:
                with self.assertRaisesRegex(EngineError, "invalid_input"):
                    await compare(LockedAppRevision("manifest", "lock", "bad_pin"))
                child.assert_not_called()
                self.assertEqual(await compare(), expected)
                child.assert_called_once_with(argv, strict_json=True)
            with patch.object(client, method, side_effect=EngineError("private_failure", stage="private", node="private")) as child:
                with self.assertRaises(EngineError) as caught:
                    await compare()
                self.assertEqual((caught.exception.code, caught.exception.stage, caught.exception.node),
                                 ("engine_failed", "", ""))
                child.assert_called_once()

    async def test_invalid_detached_reports_fail_closed(self):
        before = LockedAppRevision("before", "first", "a" * 64)
        after = LockedAppRevision("after", "second", "b" * 64)
        row = {"method": "POST", "path": "/task", "reasons": ["request_schema_changed", "plan_changed"]}
        report = {
            "schema": 1, "status": "changed", "baseline_lock_sha256": before.lock_sha256,
            "candidate_lock_sha256": after.lock_sha256, "structural_changed": True,
            "shared_route_plan_changed": True, "routes": [row],
        }
        invalid_rows = [
            {"method": "PUT"}, {"path": "/a?x=y"}, {"path": "/../secret"}, {"path": "/foo/"},
            {"reasons": ["unknown"]}, {"reasons": []}, {"reasons": "plan_changed"},
            {"reasons": ["plan_changed", "request_schema_changed"]},
            {"reasons": ["request_schema_changed", "request_schema_changed"]},
            {"reasons": ["added", "plan_changed"]}, {"reasons": ["added", "removed"]},
            {"input_schema": {"private": "content"}},
        ]
        bad = [
            dict(report, schema=True), dict(report, status="unchanged"), dict(report, routes=[]),
            dict(report, baseline_lock_sha256=after.lock_sha256), dict(report, candidate_lock_sha256=before.lock_sha256),
            dict(report, structural_changed=False), dict(report, shared_route_plan_changed=False),
            dict(report, structural_changed=1), dict(report, payload="unexpected"),
            dict(report, routes=[row, row]), dict(report, routes=[row, dict(row, method="GET")]),
            dict(report, routes=[dict(row, path=f"/task/n{i:03}") for i in range(65)]),
            *(dict(report, routes=[dict(row, **change)]) for change in invalid_rows),
        ]
        e = AsyncEngine("unused")
        for malformed in bad:
            with self.subTest(malformed=malformed), patch.object(e, "_local_command", return_value=malformed) as child:
                with self.assertRaisesRegex(EngineError, "invalid_engine_response"):
                    await e.compare_app_contracts(before, after)
                child.assert_called_once()

    @unittest.skipUnless(BINARY, "build the Go binary and set ATOMLOOM_TEST_BINARY")
    async def test_real_stock_independent_locked_shapes_and_plan_drift(self):
        def app(revision):
            result = {"n": {"ref": "steps.add"}}
            compute = {"schema": 1, "name": "compute", "inputs": {"n": "int64"}, "steps": [
                {"id": "add", "use": "integer.add@1.0.0", "with": {
                    "left": {"ref": "inputs.n"}, "right": {"value": revision},
                }},
            ], "outputs": result}
            port, kind, media = ("label", "string", "text") if revision == 0 else ("size", "int64", "json")
            report = {"schema": 1, "name": "report", "inputs": {port: kind}, "steps": [],
                      "outputs": {"n": {"ref": f"inputs.{port}"}}}
            return {"schema": 1, "name": "contract-fixture", "operations": {
                "fixture.compute@1.0.0": compute, "fixture.report@1.0.0": report,
            }, "routes": [
                {"method": "POST", "path": "/compute", "use": "fixture.compute@1.0.0", "format": "json", "output": "n"},
                {"method": "POST", "path": "/report", "use": "fixture.report@1.0.0", "format": media, "output": "n"},
            ]}

        with tempfile.TemporaryDirectory(prefix="atomloom-sdk-app-contracts-") as tmp:
            d = Path(tmp)
            revisions = []
            for i in (0, 1):
                manifest, lock = d / f"app-{i}.json", d / f"app-{i}.lock.json"
                manifest.write_text(json.dumps(app(i)), encoding="utf-8")
                output = subprocess.run([BINARY, "app-lock", manifest], check=True, capture_output=True, timeout=10)
                lock.write_bytes(output.stdout)
                revisions.append(LockedAppRevision(manifest, lock, sha256(output.stdout).hexdigest()))
            before, after = revisions
            verdict = {
                "schema": 1, "status": "changed", "baseline_lock_sha256": before.lock_sha256,
                "candidate_lock_sha256": after.lock_sha256, "structural_changed": True,
                "shared_route_plan_changed": True,
                "routes": [{"method": "POST", "path": "/compute", "reasons": ["plan_changed"]},
                           {"method": "POST", "path": "/report", "reasons": [
                               "request_schema_changed", "response_media_changed", "response_schema_changed", "plan_changed",
                           ]}],
            }
            sync, async_client = Engine(BINARY), AsyncEngine(BINARY)
            self.assertEqual(sync.compare_app_contracts(before, after), verdict)
            self.assertEqual(await async_client.compare_app_contracts(before, after), verdict)
            with self.assertRaisesRegex(EngineError, "conflict"):
                await async_client.compare_app_contracts(before, LockedAppRevision(after.manifest, after.lock, "0"*64))
            self.assertEqual(await async_client.compare_app_contracts(before, before), {
                "schema": 1, "status": "unchanged", "baseline_lock_sha256": before.lock_sha256,
                "candidate_lock_sha256": before.lock_sha256, "structural_changed": False,
                "shared_route_plan_changed": False, "routes": [],
            })
