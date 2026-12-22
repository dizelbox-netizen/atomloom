import io
import os
from pathlib import Path
import subprocess
import tempfile
from threading import Timer
import json
import unittest

from atomloom import EngineError
from atomloom.jsonl_stream import MAX_JSONL_FRAME_BYTES, read_jsonl_frames

ROOT = Path(os.getenv("ATOMLOOM_JSONL_FIXTURE",
                      str(Path(__file__).resolve().parents[2] / "examples" / "pure-jsonl-stream")))
BIN = os.getenv("ATOMLOOM_TEST_BINARY")
PIN = "928b18892e7829dd5adb16e88492e62bc9c0057d4f8e8d4054dae5c3967401ad"
RECORD = b'{"index":0,"outputs":{"n":9223372036854775807},"type":"record"}\n'
DONE = b'{"records":1,"type":"complete"}\n'


class JSONLReaderTest(unittest.TestCase):
    def test_provisional_until_exact_terminal_plus_eof(self):
        stream = io.BytesIO(RECORD + DONE)
        reader = read_jsonl_frames(stream, max_records=1)
        self.assertEqual(next(reader), {"index": 0, "outputs": {"n": (1 << 63) - 1}})
        self.assertFalse(reader.complete)
        self.assertEqual(list(reader), [])
        self.assertTrue(reader.complete)
        self.assertFalse(stream.closed)
        empty = read_jsonl_frames(io.BytesIO(b'{"records":0,"type":"complete"}\n'), max_records=1)
        self.assertEqual(list(empty), [])
        self.assertTrue(empty.complete)

    def test_malformed_oversize_and_incomplete_streams(self):
        for wire, code in (
            (RECORD, "invalid_engine_response"), (RECORD + DONE[:-1], "invalid_engine_response"),
            (RECORD + DONE + b'\n', "invalid_engine_response"),
            (RECORD + DONE + DONE, "invalid_engine_response"),
            (RECORD + DONE.replace(b'"records":1', b'"records":true'), "invalid_engine_response"),
            (RECORD + DONE.replace(b'"records":1', b'"records":0'), "invalid_engine_response"),
            (RECORD.replace(b'"index":0', b'"index":1'), "invalid_engine_response"),
            (RECORD + RECORD, "invalid_engine_response"),
            (RECORD.replace(b'"index":0', b'"index":0,"index":0'), "invalid_engine_response"),
            (RECORD.replace(b'"index":0', b'"index":false'), "invalid_engine_response"),
            (RECORD.replace(b'9223372036854775807', b'9223372036854775808'), "invalid_engine_response"),
            (RECORD.replace(b'"n"', b'"\xff"'), "invalid_engine_response"),
            (b' ' * (MAX_JSONL_FRAME_BYTES + 1), "output_limit"),
            (RECORD + RECORD.replace(b'"index":0', b'"index":1'), "output_limit"),
        ):
            with self.subTest(code=code, prefix=wire[:80]):
                stream = io.BytesIO(wire)
                reader = read_jsonl_frames(stream, max_records=1)
                for _ in range(2):
                    with self.assertRaises(EngineError) as raised:
                        list(reader)
                    self.assertEqual(raised.exception.code, code)
                    self.assertFalse(reader.complete)
                    self.assertFalse(stream.closed)
        with self.assertRaisesRegex(EngineError, "invalid_input"):
            read_jsonl_frames(io.BytesIO(), max_records=True)

    @unittest.skipUnless(BIN and (ROOT/"flow.loom.json").is_file(), "native fixture unavailable")
    def test_external_native_producer_exact_pipe(self):
        args = [BIN,"run-jsonl",ROOT/"flow.loom.json","--expect-plan",PIN,"--max-records","2"]
        with (ROOT / "input.jsonl").open("rb") as stdin:
            with subprocess.Popen(args, stdin=stdin, stdout=subprocess.PIPE, stderr=subprocess.PIPE) as producer:
                reader = read_jsonl_frames(producer.stdout, max_records=2)
                self.assertEqual([row["outputs"]["reading"] for row in reader],
                                 [(1 << 63) - 1, -(1 << 63)])
                self.assertTrue(reader.complete)
                self.assertEqual(producer.wait(timeout=10), 0)
                self.assertEqual(producer.stderr.read(), b"")
                self.assertFalse(producer.stdout.closed)

    @unittest.skipUnless(BIN and (ROOT / "flow.loom.json").is_file(), "native fixture unavailable")
    def test_external_native_partial_failure_is_not_complete(self):
        cli = Path(BIN).resolve(strict=True)
        formula = (ROOT / "flow.loom.json").resolve(strict=True)
        args = [cli, "run-jsonl", formula, "--expect-plan", PIN, "--max-records", "2"]
        with tempfile.TemporaryDirectory(prefix="atomloom-jsonl-partial-") as directory:
            root = Path(directory)
            fixture = root / "input.jsonl"
            source = b'{"n":9223372036854775807}\n{"n":"private-input-sentinel"\n'
            fixture.write_bytes(source)
            with fixture.open("rb") as stdin, subprocess.Popen(
                    args, cwd=root, stdin=stdin, stdout=subprocess.PIPE, stderr=subprocess.PIPE) as producer:
                # Bound the pipe iterator too, not only wait after consuming it.
                timer = Timer(10, producer.kill)
                timer.start()
                try:
                    reader = read_jsonl_frames(producer.stdout, max_records=2)
                    self.assertEqual(next(reader), {"index": 0, "outputs": {"reading": 9223372036854775807}})
                    self.assertFalse(reader.complete)
                    with self.assertRaisesRegex(EngineError, "invalid_engine_response"):
                        next(reader)
                    self.assertFalse(reader.complete)
                    self.assertFalse(producer.stdout.closed)
                    self.assertFalse(stdin.closed)
                    self.assertEqual(producer.wait(timeout=2), 1)
                    diagnostic = producer.stderr.read(4097)
                    self.assertLessEqual(len(diagnostic), 4096)
                    self.assertNotIn(b"private-input-sentinel", diagnostic)
                    self.assertEqual(json.loads(diagnostic), {
                        "code": "invalid_input", "stage": "atom", "message": "operation rejected",
                    })
                finally:
                    timer.cancel()
                    timer.join()
            self.assertEqual(list(root.iterdir()), [fixture])
            self.assertEqual(fixture.read_bytes(), source)

    @unittest.skipUnless(BIN and (ROOT/"flow.loom.json").is_file(), "native fixture unavailable")
    def test_published_file_validated_by_installed_reader(self):
        import json
        from tempfile import TemporaryDirectory

        with TemporaryDirectory(prefix="atomloom-sdk-jsonl-artifact-") as folder:
            directory = Path(folder)
            args = [BIN, "run-jsonl-file", ROOT/"flow.loom.json", "--expect-plan", PIN,
                    "--max-records", "2", "--directory", directory,
                    "--name", "results.jsonl", "--max-output-bytes", "65536"]
            result = directory/"results.jsonl"
            failed = subprocess.run(args, input=b'{"n":1}\n{"n":"private-fixture"}\n',
                                    capture_output=True, timeout=10)
            self.assertNotEqual(failed.returncode, 0)
            self.assertEqual(failed.stdout, b"")
            self.assertEqual(json.loads(failed.stderr)["code"], "invalid_input")
            self.assertNotIn(b"private-fixture", failed.stderr)
            self.assertEqual(list(directory.iterdir()), [])

            # A separate, intentional valid input (not an automatic retry).
            with (ROOT/"input.jsonl").open("rb") as source:
                clean = subprocess.run(args, stdin=source, capture_output=True,
                                       timeout=10, check=True)
            self.assertEqual((clean.stdout, clean.stderr), (b"", b""))
            with result.open("rb") as artifact:
                reader = read_jsonl_frames(artifact, max_records=2)
                self.assertEqual(list(reader), [
                    {"index": 0, "outputs": {"reading": (1 << 63) - 1}},
                    {"index": 1, "outputs": {"reading": -(1 << 63)}},
                ])
                self.assertTrue(reader.complete)
                self.assertFalse(artifact.closed)

            existing = result.read_bytes()
            collision = subprocess.run(args, input=b"invalid before read",
                                       capture_output=True, timeout=10)
            self.assertNotEqual(collision.returncode, 0)
            self.assertEqual(collision.stdout, b"")
            self.assertEqual(json.loads(collision.stderr)["code"], "conflict")
            self.assertEqual(list(directory.iterdir()), [result])
            self.assertEqual(result.read_bytes(), existing)
