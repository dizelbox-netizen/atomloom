import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch

from atomloom import Engine, EngineError
from atomloom._workspace_job import _MAX_JOB_BYTES

PIN = "a" * 64
JOB = "review-test"
GOOD = (
    b'{"schema":1,"id":"review-test","formula":{},'
    b'"inputs":{"max":9223372036854775807,"min":-9223372036854775808},"max_attempts":2}\n'
)


@unittest.skipUnless(os.name == "posix", "workspace-job pipe collector requires POSIX")
class WorkspaceJobSDKTest(unittest.TestCase):
    def setUp(self):
        root = tempfile.TemporaryDirectory()
        self.addCleanup(root.cleanup)
        self.root = Path(root.name)

    def fake(self, body, timeout=10):
        script = self.root / "owned-cli"
        script.write_text(f"#!{sys.executable}\nimport os, sys, time\n{body}\n", encoding="utf-8")
        script.chmod(0o700)
        return Engine(script, timeout=timeout)

    def call(self, engine, source=None, **overrides):
        kwargs = dict(expect_workspace=PIN, expect_plan=PIN, job_id=JOB, max_attempts=2)
        kwargs.update(overrides)
        return engine.build_workspace_job(source or self.root / "not-read-by-sdk", **kwargs)

    def reject(self, engine, code, source=None, **kwargs):
        with self.assertRaises(EngineError) as caught:
            self.call(engine, source, **kwargs)
        self.assertEqual(caught.exception.code, code)
        self.assertEqual(caught.exception.stage, "")
        self.assertEqual(caught.exception.node, "")
        self.assertNotIn("private-sentinel", str(caught.exception))
        self.assertIsNone(caught.exception.__cause__)

    def test_exact_bytes_argv_and_no_extra_reads(self):
        source = self.root / "not-read-by-sdk"
        expected = [
            "workspace-job", str(source), "--expect-workspace", PIN, "--expect-plan",
            PIN, "--id", JOB, "--max-attempts", "2",
        ]
        cli = self.fake(f"assert sys.argv[1:] == {expected!r}\n"
                        f"assert not sys.stdin.buffer.read()\nsys.stdout.buffer.write({GOOD!r})")
        self.assertEqual(self.call(cli), GOOD)
        self.assertFalse(source.exists())
        value = json.loads(GOOD)["inputs"]
        self.assertEqual((value["max"], value["min"]), ((1 << 63) - 1, -(1 << 63)))

    def test_invalid_arguments_and_unsupported_platform_never_dispatch(self):
        marker = self.root / "child-was-run"
        cli = self.fake(f"open({str(marker)!r}, 'w').close()")
        for change in (
            {"expect_workspace": None}, {"expect_plan": "A" * 64}, {"job_id": "not.valid"},
            {"max_attempts": True}, {"max_attempts": 17},
        ):
            with self.subTest(change=change):
                self.reject(cli, "invalid_input", **change)
        with patch("atomloom._workspace_job.os", type("FakeOS", (), {"name": "nt"})()):
            self.reject(cli, "policy_denied")
        self.assertFalse(marker.exists())

    def test_malformed_and_diagnostic_frames_refused(self):
        for data in (
            GOOD[:-1], GOOD + b"\n", GOOD[:-1] + b"\r\n", b" " + GOOD,
            GOOD.replace(b'{}', b'{"k":1,"k":2}', 1), GOOD.replace(b'"schema":1', b'"schema":true'),
            GOOD.replace(b'"max_attempts":2', b'"max_attempts":true'),
            GOOD.replace(b'review-test', b'private-sentinel'), GOOD.replace(b'{}', b'null'),
            GOOD.replace(b'"max":9223372036854775807', b'"max":9223372036854775808'),
            GOOD.replace(b'"min":-9223372036854775808', b'"min":-1.0'),
            GOOD.replace(b'"inputs":', b'"extra":0,"inputs":'),
        ):
            with self.subTest(frame=data[:34]):
                self.reject(self.fake(f"sys.stdout.buffer.write({data!r})"), "invalid_engine_response")
        for body, code in (
            (f"print('private-sentinel', file=sys.stderr)\nsys.stdout.buffer.write({GOOD!r})",
             "invalid_engine_response"),
            (f"sys.stdout.buffer.write({GOOD!r})\nsys.exit(2)", "engine_failed"),
            ('print(\'{"code":"conflict","stage":"private-sentinel"}\', file=sys.stderr)\nsys.exit(2)',
             "conflict"),
            ('print(\'{"code":"private-sentinel"}\', file=sys.stderr)\nsys.exit(2)', "engine_failed"),
            (f"sys.stdout.buffer.write(b'x' * {_MAX_JOB_BYTES + 1})", "output_limit"),
            ("sys.stderr.buffer.write(b'x' * 8193)", "output_limit"),
        ):
            with self.subTest(code=code):
                self.reject(self.fake(body), code)

    def test_exact_output_boundary(self):
        prefix = b'{"schema":1,"id":"review-test","formula":{},"inputs":{"padding":"'
        suffix = b'"},"max_attempts":2}\n'
        size = _MAX_JOB_BYTES - len(prefix) - len(suffix)
        program = f"sys.stdout.buffer.write({prefix!r} + b'x' * {size} + {suffix!r})"
        self.assertEqual(len(self.call(self.fake(program))), _MAX_JOB_BYTES)

    def test_whole_job_depth_matches_native_admission(self):
        prefix = b'{"schema":1,"id":"review-test","formula":{},"inputs":{"n":'
        suffix = b'},"max_attempts":2}\n'
        # Job depth 0, inputs depth 1, outermost array depth 2.
        allowed = prefix + b"[" * 46 + b"0" + b"]" * 46 + suffix
        self.assertEqual(self.call(self.fake(f"sys.stdout.buffer.write({allowed!r})")), allowed)
        refused = prefix + b"[" * 47 + b"0" + b"]" * 47 + suffix
        self.reject(self.fake(f"sys.stdout.buffer.write({refused!r})"), "invalid_engine_response")

    def test_native_sqlite_and_authored_bundle_bytes_and_check(self):
        binary = os.environ.get("ATOMLOOM_TEST_WORKSPACE_JOB_BINARY")
        examples = os.environ.get("ATOMLOOM_TEST_WORKSPACE_JOB_EXAMPLES")
        if not binary or not examples:
            self.skipTest("requires frozen native workspace-job binary and public fixtures")
        examples = Path(examples)
        fixtures = (
            (
                "sqlite-index-audit/AtomLoom-Saved-SQLite-Index-Audit-Workspace.json",
                "4a59f3ee7e3162635a05f89d2e79679b1ad6e12bb827471363d8fd9ce8c9d7f4",
                "ff94576aa44ad83fbef7be86582b9cc8501ce2acfff1fadf087027c00c21c66d",
                False,
            ),
            (
                "two-revision-worker-replay/AtomLoom-Historical-Replay-Workspace.json",
                "f96245d1bfea709c9feaabd234559a53fa43255be4fe43f17f760146d67a0912",
                "1ad4694f999fb6cc3649e753ce300e99d1ee64aecc34d2c683666f2741c3d5d6",
                True,
            ),
        )
        engine = Engine(binary)
        for index, (relative, workspace_pin, plan_pin, bundle) in enumerate(fixtures):
            with self.subTest(bundle=bundle):
                source = examples / relative
                before = source.stat().st_mtime_ns
                artifact = self.call(engine, source, expect_workspace=workspace_pin, expect_plan=plan_pin)
                native = subprocess.run(
                    [binary, "workspace-job", str(source), "--expect-workspace", workspace_pin,
                     "--expect-plan", plan_pin, "--id", JOB, "--max-attempts", "2"],
                    stdin=subprocess.DEVNULL, capture_output=True, timeout=15, check=True,
                )
                self.assertEqual(native.stderr, b"")
                self.assertEqual(artifact, native.stdout)
                self.assertEqual("definitions" in json.loads(artifact)["formula"], bundle)
                job_file = self.root / f"job-{index}.json"
                with os.fdopen(os.open(job_file, os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o600), "wb") as f:
                    f.write(artifact)
                checked = engine.queue_check_job(job_file)
                self.assertEqual(checked.plan_sha256, plan_pin)
                self.assertEqual(source.stat().st_mtime_ns, before)
                self.reject(engine, "conflict", source, expect_workspace=workspace_pin)
        self.assertEqual(sorted(path.name for path in self.root.iterdir()), ["job-0.json", "job-1.json"])
