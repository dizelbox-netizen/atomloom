import os
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

from atomloom import Engine, EngineError

ROOT = Path(__file__).resolve().parents[2]
BINARY = os.getenv("ATOMLOOM_TEST_BINARY")
QUEUE_SUPPORTED = sys.platform.startswith(("darwin", "linux", "freebsd"))


class QueueResultTest(unittest.TestCase):
    def test_fixed_argv_and_exact_requested_id(self):
        directory = Path("--private queue")
        engine = Engine("atomloom-test")
        result = {"job": "A_1", "status": "succeeded", "result": {}}
        with patch.object(engine, "_call", return_value=result) as call:
            self.assertEqual(engine.queue_result(directory, "A_1"), result)
            call.assert_called_once_with(
                ["queue-result", "--dir", str(directory.absolute()), "--job", "A_1"], strict_json=True,
            )
        for invalid in (None, "", 1, "../A_1", "-A", "1A", "Ä", "A\0", "A\n", "A" * 65):
            with self.subTest(invalid=invalid), patch.object(engine, "_call") as call:
                with self.assertRaises(EngineError) as cm:
                    engine.queue_result(directory, invalid)
                self.assertEqual(cm.exception.code, "invalid_input")
                call.assert_not_called()

    def test_malformed_responses_fail_closed(self):
        prefix = b'{"job":"exact","status":"succeeded","result":'
        cases = (
            b'{"job":"other","status":"succeeded","result":{}}',
            b'{"job":"exact","status":"queued","result":{}}',
            prefix + b'{},"inputs":{"secret":true}}',
            prefix + b'[]}',
            prefix + b'null}',
            prefix + b'{"n":1,"n":2}}',
            prefix + b'{"n":1.0}}',
            prefix + b'{"n":1e0}}',
            prefix + b'{"n":[NaN]}}',
            prefix + b'{"n":9223372036854775808}}',
            prefix + b'{"n":-9223372036854775809}}',
        )
        for body in cases:
            with self.subTest(body=body), patch(
                "atomloom.subprocess.run", return_value=subprocess.CompletedProcess([], 0, body, b""),
            ):
                with self.assertRaises(EngineError) as cm:
                    Engine().queue_result("explicit", "exact")
                self.assertEqual(cm.exception.code, "invalid_engine_response")

    @unittest.skipUnless(BINARY, "build the Go binary and set ATOMLOOM_TEST_BINARY")
    def test_real_cli_synthetic_result_is_exact_and_read_only(self):
        engine = Engine(BINARY)
        with tempfile.TemporaryDirectory() as tmp:
            store = Path(tmp) / "private queue"
            with self.assertRaises(EngineError) as cm:
                engine.queue_result(store, "max-boundary")
            self.assertEqual(cm.exception.code, "source_unavailable")
            self.assertFalse(store.exists())
            if not QUEUE_SUPPORTED:
                return
            for label, expected in (
                ("max-boundary", 9223372036854775807), ("min-boundary", -9223372036854775808),
            ):
                fixture = ROOT / "examples" / "queued-pure-flow" / f"{label}.json"
                subprocess.run(
                    [BINARY, "queue-submit", "--dir", str(store), "--job", str(fixture)],
                    check=True, capture_output=True, timeout=10,
                )
                state = store / "state.json"
                before = state.read_bytes()
                with self.assertRaises(EngineError) as cm:
                    engine.queue_result(store, label)
                self.assertEqual(cm.exception.code, "temporary")
                self.assertEqual(state.read_bytes(), before)
                subprocess.run(
                    [BINARY, "queue-run", "--dir", str(store), "--node", "local-a", "--limit", "1"],
                    check=True, capture_output=True, timeout=15,
                )
                before = state.read_bytes()
                result = engine.queue_result(store, label)
                self.assertEqual(result, {"job": label, "status": "succeeded", "result": {"result": expected}})
                self.assertIs(type(result["result"]["result"]), int)
                self.assertEqual(engine.queue_result(store, label), result)
                with self.assertRaises(EngineError) as cm:
                    engine.queue_result(store, "unknown")
                self.assertEqual(cm.exception.code, "source_unavailable")
                self.assertEqual(state.read_bytes(), before)
