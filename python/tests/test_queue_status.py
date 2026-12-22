import asyncio
import json
import os
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

from atomloom import AsyncEngine, Engine, EngineError

ROOT = Path(__file__).resolve().parents[2]
BINARY = os.getenv("ATOMLOOM_TEST_BINARY")
QUEUE_SUPPORTED = sys.platform.startswith(("darwin", "linux", "freebsd"))
REPORT = {
    "status": "ok",
    "counts": {
        "queued": 1, "running": 0, "retrying": 2,
        "succeeded": 3, "rejected": 4, "canceled": 5,
    },
    "retained": 15,
    "retired": 7,
    "retained_limit": 256,
    "retired_limit": 65536,
}


class QueueStatusTest(unittest.TestCase):
    def test_fixed_argv_and_explicit_path(self):
        directory = Path("--private queue")
        engine = Engine("atomloom-test")
        with patch.object(engine, "_call", return_value=REPORT) as call:
            self.assertEqual(engine.queue_status(directory), REPORT)
            call.assert_called_once_with(
                ["queue-status", "--dir", str(directory.absolute())], strict_json=True,
            )
        for invalid in ("", "bad\0path", b"bytes", None):
            with self.subTest(invalid=invalid), patch.object(engine, "_call") as call:
                with self.assertRaises(EngineError) as cm:
                    engine.queue_status(invalid)
                self.assertEqual(cm.exception.code, "invalid_input")
                call.assert_not_called()

    def test_wrong_shape_types_counts_or_private_fields_are_rejected(self):
        def changed(**fields):
            return dict(REPORT, **fields)

        cases = (
            None,
            [],
            changed(status="other"),
            changed(retained=15.0),
            changed(retained=14),
            changed(retained_limit=14),
            changed(retired=-1),
            changed(retired=65537),
            changed(counts=dict(REPORT["counts"], queued=True)),
            changed(counts=dict(REPORT["counts"], running=-1)),
            changed(counts=dict(REPORT["counts"], job_id="private")),
            changed(counts={"queued": 15}),
            changed(task_payload={}),
        )
        engine = Engine()
        for invalid in cases:
            with self.subTest(invalid=invalid), patch.object(engine, "_call", return_value=invalid):
                with self.assertRaises(EngineError) as cm:
                    engine.queue_status("explicit")
                self.assertEqual(cm.exception.code, "invalid_engine_response")

    def test_explicit_lease_view_validates_time_and_count_partition(self):
        engine = Engine()
        at = "2026-12-20T10:15:00.000000001+03:00"
        timing = {"at": "2026-12-20T07:15:00.000000001Z", "running_active": 0,
                  "running_expired": 0, "retry_due": 1, "retry_waiting": 1}
        full = dict(REPORT, leases=timing)
        with patch.object(engine, "_call", return_value=full) as call:
            self.assertEqual(engine.queue_status_at("explicit", at=at), full)
            call.assert_called_once_with(
                ["queue-status", "--dir", str(Path("explicit").absolute()), "--at", at], strict_json=True,
            )
        for invalid in ("2026-12-20", "2026-02-30T00:00:00Z", "0001-01-01T00:00:00Z",
                        "0001-01-01T00:00:00+01:00", True, None):
            with patch.object(engine, "_call") as call:
                with self.assertRaisesRegex(EngineError, "invalid_input"):
                    engine.queue_status_at("explicit", at=invalid)
                call.assert_not_called()
        for invalid in (REPORT, dict(full, leases=dict(timing, running_expired=True)),
                        dict(full, leases=dict(timing, retry_waiting=0)),
                        dict(full, leases=dict(timing, at="2026-12-20T07:15:00Z")),
                        dict(full, leases=dict(timing, job_id="private"))):
            with patch.object(engine, "_call", return_value=invalid):
                with self.assertRaisesRegex(EngineError, "invalid_engine_response"):
                    engine.queue_status_at("explicit", at=at)

    def test_duplicate_json_and_cli_error(self):
        wire = json.dumps(REPORT).encode()
        duplicates = wire.replace(b'"queued": 1', b'"queued": 1, "queued": 1')
        with patch("atomloom.subprocess.run", return_value=subprocess.CompletedProcess([], 0, duplicates, b"")):
            with self.assertRaises(EngineError) as cm:
                Engine().queue_status("explicit")
            self.assertEqual(cm.exception.code, "invalid_engine_response")
        failure = b'{"code":"source_unavailable","stage":"read","node":""}'
        with patch("atomloom.subprocess.run", return_value=subprocess.CompletedProcess([], 1, b"", failure)):
            with self.assertRaises(EngineError) as cm:
                Engine().queue_status("explicit")
            self.assertEqual((cm.exception.code, cm.exception.stage), ("source_unavailable", "read"))

    @unittest.skipUnless(BINARY, "build the Go binary and set ATOMLOOM_TEST_BINARY")
    def test_real_cli_synthetic_store_is_not_modified(self):
        engine = Engine(BINARY)
        with tempfile.TemporaryDirectory() as tmp:
            store = Path(tmp) / "private queue"
            with self.assertRaises(EngineError) as cm:
                engine.queue_status(store)
            self.assertEqual(cm.exception.code, "source_unavailable")
            self.assertFalse(store.exists())
            if not QUEUE_SUPPORTED:
                return
            fixture = ROOT / "examples" / "queued-pure-flow" / "max-boundary.json"
            subprocess.run(
                [BINARY, "queue-submit", "--dir", str(store), "--job", str(fixture)],
                check=True, capture_output=True, timeout=10,
            )

            def contents():
                return {p.name: p.read_bytes() for p in store.iterdir() if p.is_file()}

            before = contents()
            self.assertIn("state.json", before)
            result = engine.queue_status(store)
            self.assertEqual(result["status"], "ok")
            self.assertEqual(result["retained"], 1)
            self.assertEqual(result["retired"], 0)
            self.assertEqual(result["counts"], dict.fromkeys(REPORT["counts"], 0) | {"queued": 1})
            self.assertEqual(contents(), before)

            at = "2026-12-20T07:15:00.000000001Z"
            timed = dict(result, leases={"at": at, "running_active": 0, "running_expired": 0,
                                        "retry_due": 0, "retry_waiting": 0})
            self.assertEqual(engine.queue_status_at(store, at=at), timed)
            self.assertEqual(asyncio.run(AsyncEngine(BINARY).queue_status_at(store, at=at)), timed)
            self.assertEqual(contents(), before)
