import asyncio
from dataclasses import FrozenInstanceError, asdict
from hashlib import sha256
import json
import os
from pathlib import Path
import runpy
import subprocess
from tempfile import TemporaryDirectory
import unittest

from atomloom import AsyncEngine, Engine, EngineError
from atomloom._app_admission import admission_args, admission_report, admission_response


def encode(value):
    return json.dumps(value, separators=(",", ":")).encode() + b"\n"


PINS = tuple(str(i) * 64 for i in range(1, 6))
ROUTE = "/review"
EXPECTED = ["both_admitted", "baseline_only", "candidate_only",
            "neither_admitted", "neither_admitted"]


def sample_report():
    return dict(schema=1, status="compared_admission", method="POST", path=ROUTE,
                baseline_lock_sha256=PINS[0], candidate_lock_sha256=PINS[1],
                baseline_plan_sha256=PINS[2], candidate_plan_sha256=PINS[3], suite_sha256=PINS[4],
                cases=5, both_admitted=1, baseline_only=1, candidate_only=1, neither_admitted=2,
                outcomes=[dict(index=i, status=s) for i, s in enumerate(EXPECTED, 1)])


class AppAdmissionCompareSDKTest(unittest.TestCase):
    def test_closed_and_immutable(self):
        report = admission_report(encode(sample_report()), ROUTE, PINS)
        self.assertEqual([row.status for row in report.outcomes], EXPECTED)
        with self.assertRaises(FrozenInstanceError):
            report.outcomes[0].status = "other"

        for edit in (
            lambda row: row.update(cases=True),
            lambda row: row.update(neither_admitted=1),
            lambda row: row.update(both_admitted=True),
            lambda row: row.update(suite_sha256="0"*64),
            lambda row: row.update(method="GET"),
            lambda row: row.update(result="secret"),
            lambda row: row["outcomes"][0].update(index=True),
            lambda row: row["outcomes"][0].update(index=2),
            lambda row: row["outcomes"][0].update(status="unknown"),
            lambda row: row["outcomes"][0].update(value="secret"),
        ):
            row = sample_report()
            edit(row)
            with self.assertRaisesRegex(EngineError, "^AtomLoom: invalid_engine_response$"):
                admission_report(encode(row), ROUTE, PINS)
        clean = encode(sample_report())
        for raw in (clean[:-1], clean + clean, clean.replace(b'{"schema":1,', b'{"schema":1,"schema":1,'),
                    b" " + clean, b"{" + b" "*4096 + b"}\n"):
            with self.assertRaisesRegex(EngineError, "^AtomLoom: invalid_engine_response$"):
                admission_report(raw, ROUTE, PINS)
        with self.assertRaisesRegex(EngineError, "^AtomLoom: engine_failed$"):
            admission_response(1, clean, b"private detail", ROUTE, PINS)
        with self.assertRaisesRegex(EngineError, "^AtomLoom: invalid_engine_response$"):
            admission_response(0, clean, b"warning", ROUTE, PINS)

    def test_argument_validation(self):
        for paths, route, pins in [
            (("suite", "-", "lock", "candidate", "lock2"), ROUTE, PINS),
            (("suite", "app", "lock", "candidate", "--lock"), ROUTE, PINS),
            (("suite", "app", "lock", "candidate", "lock2"), "/path?query", PINS),
            (("suite", "app", "lock", "candidate", "lock2"), ROUTE, (*PINS[:-1], "X" * 64)),
        ]:
            with self.assertRaisesRegex(EngineError, "^AtomLoom: invalid_input$"):
                admission_args(paths, route, pins)

    @unittest.skipUnless(os.environ.get("ATOMLOOM_APP_ADMISSION_CLI")
                         and os.environ.get("ATOMLOOM_APP_ADMISSION_FIXTURE"), "native CLI/fixture opt in")
    def test_native_sync_and_async(self):
        binary = Path(os.environ["ATOMLOOM_APP_ADMISSION_CLI"]).resolve()
        directory = Path(os.environ["ATOMLOOM_APP_ADMISSION_FIXTURE"]).resolve()
        fixture = runpy.run_path(str(directory / "check.py"))
        suite = directory / "suite.json"
        raw = suite.read_bytes()
        expected = fixture["oracle"](json.loads(raw))
        self.assertEqual([row["status"] for row in expected], EXPECTED)
        digest = lambda raw: sha256(raw).hexdigest()

        def cli(*args):
            run = subprocess.run([binary, *args], capture_output=True, timeout=10, check=True)
            self.assertEqual(run.stderr, b"")
            return run.stdout

        with TemporaryDirectory() as temp:
            root = Path(temp)

            def locked(name, nullable, cap):
                manifest, lock = root / f"{name}.json", root / f"{name}.lock.json"
                manifest.write_bytes(encode(fixture["fixture"](nullable, cap)))
                wire = cli("app-lock", manifest)
                lock.write_bytes(wire)
                return manifest, lock, digest(wire), json.loads(wire)["routes"][0]["plan_sha256"]

            a, al, ap, aplan = locked("baseline", False, 2)
            b, bl, bp, bplan = locked("candidate", True, 1)
            self.assertEqual(aplan, bplan)
            self.assertNotEqual(ap, bp)
            args = dict(baseline_manifest=a, baseline_lock=al, candidate_manifest=b, candidate_lock=bl,
                        expect_baseline_lock=ap, expect_candidate_lock=bp, expect_baseline_plan=aplan,
                        expect_candidate_plan=bplan, expect_suite=digest(raw))
            direct = cli("compare-app-request-admission", suite, digest(raw), "POST", ROUTE, aplan, bplan,
                         "--baseline", a, al, ap, "--candidate", b, bl, bp)
            native = json.loads(direct)
            self.assertNotIn(b"9223372036854775807", direct)

            sync = Engine(binary)
            actual = sync.compare_app_request_admission(suite, ROUTE, **args)
            report = asdict(actual)
            report["outcomes"] = list(report["outcomes"])
            self.assertEqual(dict(report, schema=1, status="compared_admission", method="POST"), native)
            self.assertEqual(report["outcomes"], expected)
            for pin, supplied in (("expect_suite", suite), ("expect_candidate_lock", root / "unread.json")):
                with self.assertRaisesRegex(EngineError, "^AtomLoom: conflict$"):
                    sync.compare_app_request_admission(supplied, ROUTE, **dict(args, **{pin: "0"*64}))

            async def check_async():
                engine = AsyncEngine(binary)
                self.assertEqual(await engine.compare_app_request_admission(suite, ROUTE, **args), actual)
                with self.assertRaisesRegex(EngineError, "^AtomLoom: conflict$"):
                    await engine.compare_app_request_admission(
                        root / "unread.json", ROUTE, **dict(args, expect_baseline_plan="0"*64))

            asyncio.run(check_async())


if __name__ == "__main__":
    unittest.main()
