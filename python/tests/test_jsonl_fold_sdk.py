"""Final-only POSIX fold transport and strict native-style receipts."""
import json
import os
import subprocess
import selectors
from pathlib import Path
import sys
from tempfile import TemporaryDirectory
import unittest
from types import SimpleNamespace
from unittest.mock import patch

from atomloom import Engine, EngineError, JSONLFoldResult

BINARY = os.getenv("ATOMLOOM_TEST_BINARY")
POSIX = os.name == "posix" and hasattr(os, "O_NOFOLLOW")
PIN = "53c03d7ddcddac515c1a9b15df2cdac5969217ea28bad3e2292b2f3902c9313f"
HI = (1 << 63) - 1
LO = -(1 << 63)
FORMULA = """loom 1;
formula sdk_reduce;
input item: object;
input state: object;
let value = object.get_int64@1.0.0(object = $inputs.item, field = "n");
let next = object.set_int64@1.0.0(object = $inputs.state, field = "last", value = $steps.value);
output state = $steps.next;
"""


@unittest.skipUnless(POSIX, "the synchronous fold transport requires POSIX")
class JSONLFoldSDKTest(unittest.TestCase):
    def setUp(self):
        temporary = TemporaryDirectory(prefix="atomloom-fold-sdk-")
        self.addCleanup(temporary.cleanup)
        self.root = Path(temporary.name)
        self.source = self.root / "driver.loom"
        self.initial = self.root / "initial.json"
        self.data = self.root / "owned.jsonl"
        self.initial.write_text('{"last":0}', encoding="utf-8")
        self.data.write_bytes(b'{"n":1}\n')

    def cli(self, program, timeout=5):
        path = self.root / "fake-cli"
        path.write_text(f"#!{sys.executable}\nimport os, sys, time\n{program}\n", encoding="utf-8")
        path.chmod(0o700)
        return Engine(path, timeout=timeout)

    def call(self, engine, *, source=None, pin=PIN, limit=2):
        return engine.fold_jsonl(self.source, self.initial, source or self.data,
                                 expect_plan=pin, max_records=limit)

    def reject(self, engine, code, **options):
        with self.assertRaises(EngineError) as rejected:
            self.call(engine, **options)
        self.assertEqual(rejected.exception.code, code)
        self.assertNotIn("private-sentinel", str(rejected.exception))
        self.assertEqual(rejected.exception.stage, "")
        self.assertEqual(rejected.exception.node, "")

    def test_exact_terminal_shape_and_wire(self):
        source = f'{{"n":{LO}}}\r\n{{"n":{HI}}}'.encode()
        self.data.write_bytes(source)
        expected = {"records": 2, "state": {"a": LO, "b": HI, "text": "Я", "null": None}}
        raw = (json.dumps(expected, ensure_ascii=False) + "\n").encode()
        argv = ["fold-jsonl", str(self.source), "--expect-plan", PIN,
                "--initial", str(self.initial), "--max-records", "2"]
        program = (f"assert sys.argv[1:] == {argv!r}\n"
                   f"assert sys.stdin.buffer.read() == {source!r}\n"
                   f"sys.stdout.buffer.write({raw!r})")
        result = self.call(self.cli(program))
        self.assertEqual(result, JSONLFoldResult(2, expected["state"]))
        self.assertNotIn("Я", repr(result))
        self.assertEqual(self.data.read_bytes(), source)

    def test_rejects_malformed_or_nonfinal_receipts(self):
        for raw in (
            b"", b'{"records":1,"state":{}}', b'{"records":1,"state":{}}\n\n',
            b'{"records":1,"state":{}}\r\n', b'{"records":1,"state":{}}\nextra',
            b'{"records":true,"state":{}}\n', b'{"records":3,"state":{}}\n',
            b'{"records":-1,"state":{}}\n', b'{"records":1,"state":[] }\n',
            b'{"records":1,"records":0,"state":{}}\n',
            b'{"records":1,"state":{"x":1,"x":2}}\n',
            b'{"records":1,"state":{"n":9223372036854775808}}\n',
            b'{"records":1,"state":{"n":1.0}}\n', b'{"records":1,"state":{"n":NaN}}\n',
            b'{"records":1,"state":{"text":"\\ud800"}}\n',
            b'{"records":1,"state":{"text":"\xff"}}\n',
            b'{"records":1,"state":{},"debug":"private-sentinel"}\n',
        ):
            with self.subTest(raw=raw):
                self.reject(self.cli(f"sys.stdout.buffer.write({raw!r})"), "invalid_engine_response")

    def test_bad_exit_and_bounded_pipes(self):
        success = 'print(\'{"records":0,"state":{}}\', flush=True)'
        self.reject(self.cli(success + '\nprint(\'{"code":"conflict","stage":"private-sentinel"}\', file=sys.stderr)\nsys.exit(1)'),
                    "conflict")
        self.reject(self.cli('print(\'{"code":"private-sentinel"}\', file=sys.stderr)\nsys.exit(1)'),
                    "engine_failed")
        self.reject(self.cli(success + '\nprint("private-sentinel", file=sys.stderr)'),
                    "invalid_engine_response")
        self.reject(self.cli('sys.stdout.write("x" * 70000)'), "output_limit")
        self.reject(self.cli('sys.stderr.write("x" * 9000)'), "output_limit")
        near = '{"records":1,"state":{"x":"' + 'x' * 65535 + '"}}\n'
        self.reject(self.cli(f"sys.stdout.buffer.write({near.encode()!r})"), "invalid_engine_response")

    def test_state_depth_matches_native_standalone_state(self):
        def at_depth(depth, value):
            for _ in range(depth - 1):
                value = [value]
            return {"root": value}

        for value in (0, [], {}):
            with self.subTest(value=value):
                good = {"records": 0, "state": at_depth(48, value)}
                raw = (json.dumps(good) + "\n").encode()
                self.assertEqual(
                    self.call(self.cli(f"sys.stdout.buffer.write({raw!r})")).state,
                    good["state"],
                )
                raw = (json.dumps({"records": 0, "state": at_depth(49, value)}) + "\n").encode()
                self.reject(self.cli(f"sys.stdout.buffer.write({raw!r})"), "invalid_engine_response")

    def test_withheld_eof_deadline_reaps_owned_child(self):
        pid_file = self.root / "pid"
        program = (
            f"open({str(pid_file)!r}, 'w').write(str(os.getpid()))\n"
            'print(\'{"records":0,"state":{}}\', flush=True)\n'
            "time.sleep(30)"
        )
        clock = SimpleNamespace(now=0.0)
        real_selector = selectors.DefaultSelector
        testcase = self

        class StartedSelector(real_selector):
            def select(self, timeout=None):
                # Wait for actual pipe readiness. The child writes the PID
                # first, so advancing the clock cannot race its startup.
                events = super().select(timeout)
                testcase.assertTrue(events, "owned child did not start")
                testcase.assertGreater(int(pid_file.read_text()), 0)
                clock.now = 20.0
                return events

        with patch("atomloom._bounded_cli.time", SimpleNamespace(monotonic=lambda: clock.now)), \
                patch("atomloom._bounded_cli.selectors.DefaultSelector", StartedSelector):
            self.reject(self.cli(program, timeout=10), "deadline")
        with self.assertRaises(ProcessLookupError):
            os.kill(int(pid_file.read_text()), 0)

    def test_unsafe_or_oversize_input_not_passed_to_child(self):
        marker = self.root / "ran"
        engine = self.cli(f"open({str(marker)!r}, 'w').close()")
        fifo = self.root / "fifo"
        os.mkfifo(fifo)
        symbolic = self.root / "link"
        symbolic.symlink_to(self.data)
        for path in (fifo, symbolic, self.root, self.root / "missing"):
            self.reject(engine, "invalid_input", source=path)
        for limit in (True, 0, 100001):
            self.reject(engine, "invalid_input", limit=limit)
        self.reject(engine, "invalid_input", pin="A" * 64)
        with self.data.open("rb+") as stream:
            stream.truncate((64 << 20) + 1)
        self.reject(engine, "limit")
        self.assertFalse(marker.exists())

    @unittest.skipUnless(BINARY, "actual final-only native binary required")
    def test_native_signed_values_clean_eof_and_limit(self):
        self.source.write_text(FORMULA, encoding="utf-8")
        native = Engine(BINARY)
        receipt = subprocess.check_output([BINARY, "contract-text", self.source], timeout=5)
        pin = json.loads(receipt)["plan_hash"]
        self.data.write_bytes(f'{{"n":{LO}}}\r\n{{"n":{HI}}}'.encode())
        self.assertEqual(self.call(native, pin=pin), JSONLFoldResult(2, {"last": HI}))
        self.reject(native, "limit", pin=pin, limit=1)
        self.data.write_bytes(b"")
        self.assertEqual(self.call(native, pin=pin), JSONLFoldResult(0, {"last": 0}))
        for depth in (48, 49):
            nested = {"deep": 0}
            for _ in range(1, depth):
                nested = {"deep": nested}
            self.initial.write_text(json.dumps(nested), encoding="utf-8")
            if depth == 48:
                self.assertEqual(self.call(native, pin=pin), JSONLFoldResult(0, nested))
            else:
                self.reject(native, "limit", pin=pin)
        self.initial.write_text('{"last":0}', encoding="utf-8")
        self.data.write_bytes(b'{"n":1}\n{"n":')
        self.reject(native, "invalid_input", pin=pin)
        self.initial.unlink()
        self.reject(native, "conflict", pin="0" * 64)
