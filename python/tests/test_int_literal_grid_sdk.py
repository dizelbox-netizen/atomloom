import asyncio
from dataclasses import FrozenInstanceError
import hashlib
import itertools
import json
import os
from pathlib import Path
import sys
from tempfile import TemporaryDirectory
import unittest

from atomloom import AsyncEngine, Engine, EngineError, IntLiteralGridReport


PINS = {
    "expect_request": "e0ad61e28bf4ac5530baed68eb1b04b18c94d7e05376e2feedad312c7d720b30",
    "expect_file": "32dcb092f147f4aac2abde78c08308fdf25d1d84a95c92cecb454728f4fb46be",
    "expect_incumbent": "8ae1747de6d4b261599865f46c9675ab09eb068c17c09de5f18d2ebfdc93e946",
}
MIN, MAX = -(1 << 63), (1 << 63) - 1


def encoded(value):
    return (json.dumps(value, separators=(",", ":")) + "\n").encode()


def synthetic():
    return dict(
        schema=1, status="int_literal_grid_audit", incumbent_plan=PINS["expect_incumbent"],
        axes=[dict(step="a", port="b", values=[MIN, MAX]),
              dict(step="c", port="b", values=[-1, 1])],
        cases=2, runs=10, budget=dict(max_runs=10, max_steps_per_run=8),
        baseline=dict(correct=1, failed=1),
        trials=[
            dict(values=list(pair), plan_hash="a" * 64, correct=2, failed=0,
                 regressions=0, improvements=1)
            for pair in itertools.product((MIN, MAX), (-1, 1))
        ],
    )


@unittest.skipUnless(os.name == "posix", "bounded synchronous local transport")
class IntLiteralGridSDKTest(unittest.TestCase):
    def test_native_fixture(self):
        binary = os.getenv("ATOMLOOM_GRID_TEST_BIN")
        directory = os.getenv("ATOMLOOM_GRID_TEST_FIXTURE")
        if not binary or not directory:
            self.skipTest("supply stock CLI and exact checked-in grid example")
        request = Path(directory) / "request.json"
        incumbent = Path(directory) / "incumbent.loom"
        self.assertEqual(hashlib.sha256(request.read_bytes()).hexdigest(), PINS["expect_request"])
        self.assertEqual(hashlib.sha256(incumbent.read_bytes()).hexdigest(), PINS["expect_file"])
        for client in (Engine(binary), AsyncEngine(binary)):
            def call(**overrides):
                result = client.audit_int_literal_grid(request, incumbent, **(PINS | overrides))
                return asyncio.run(result) if asyncio.iscoroutine(result) else result

            report = call()
            self.assertIsInstance(report, IntLiteralGridReport)
            self.assertEqual((report.cases, report.runs, report.baseline.correct), (3, 15, 1))
            self.assertEqual(tuple(axis.values for axis in report.axes), ((-1, 1), (-1, 1)))
            self.assertEqual(tuple(t.values for t in report.trials), tuple(itertools.product((-1, 1), repeat=2)))
            self.assertEqual(tuple(t.correct for t in report.trials), (1, 2, 2, 3))
            self.assertEqual(tuple(t.improvements for t in report.trials), (0, 1, 1, 2))
            self.assertTrue(all(t.failed == t.regressions == 0 for t in report.trials))
            self.assertEqual(report.trials[0].plan_hash, PINS["expect_incumbent"])
            for key in PINS:
                with self.subTest(pin=key, client=type(client).__name__), self.assertRaisesRegex(EngineError, "^AtomLoom: conflict$"):
                    call(**{key: "0" * 64})

    def test_closed_wire_and_owned_cancellation(self):
        with TemporaryDirectory() as directory:
            root = Path(directory)
            exe, out, pid, slow = (root / name for name in ("fake", "stdout", "pid", "slow"))
            request, incumbent = root / "request.json", root / "incumbent.loom"
            argv = [
                "audit-int-literal-grid", str(request), str(incumbent), "--expect-request",
                PINS["expect_request"], "--expect-file", PINS["expect_file"], "--expect-incumbent",
                PINS["expect_incumbent"],
            ]
            exe.write_text(
                f"#!{sys.executable}\nimport os, sys, time\nfrom pathlib import Path\n"
                f"Path({str(pid)!r}).write_text(str(os.getpid()))\n"
                f"assert sys.argv[1:] == {argv!r}\nassert sys.stdin.buffer.read() == b''\n"
                f"if Path({str(slow)!r}).exists(): time.sleep(60)\n"
                f"os.write(1, Path({str(out)!r}).read_bytes())\n", encoding="utf-8",
            )
            exe.chmod(0o700)
            for client in (Engine(exe), AsyncEngine(exe, parallelism=1)):
                def call(req=request, **overrides):
                    result = client.audit_int_literal_grid(req, incumbent, **(PINS | overrides))
                    return asyncio.run(result) if asyncio.iscoroutine(result) else result

                pid.unlink(missing_ok=True)
                with self.assertRaisesRegex(EngineError, "^AtomLoom: invalid_input$"):
                    call(expect_file="bad")
                with self.assertRaisesRegex(EngineError, "^AtomLoom: invalid_input$"):
                    call("-")
                self.assertFalse(pid.exists())
                out.write_bytes(encoded(synthetic()))
                dto = call()
                self.assertEqual(dto.axes[0].values, (MIN, MAX))
                with self.assertRaises(FrozenInstanceError):
                    dto.axes[0].step = "edited"
                with self.assertRaises(FrozenInstanceError):
                    dto.trials[0].correct = 0
                checks = (
                    lambda v: v.update(winner="secret"),
                    lambda v: v.update(incumbent_plan="0" * 64),
                    lambda v: v.update(runs=True),
                    lambda v: v["axes"][0].update(values=[MAX, MIN]),
                    lambda v: v["axes"][0].update(values=[MIN - 1, MAX]),
                    lambda v: v["trials"].reverse(),
                    lambda v: v["trials"][0].update(improvements=0),
                    lambda v: v["trials"][0].update(failed=1),
                    lambda v: v["baseline"].update(failed=2),
                )
                for change in checks:
                    value = synthetic()
                    change(value)
                    out.write_bytes(encoded(value))
                    with self.assertRaisesRegex(EngineError, "^AtomLoom: invalid_engine_response$"):
                        call()
                for malformed in (
                    encoded(synthetic())[:-1],
                    encoded(synthetic()).replace(b'"runs":10', b'"runs":10,"runs":10', 1),
                ):
                    out.write_bytes(malformed)
                    with self.assertRaisesRegex(EngineError, "^AtomLoom: invalid_engine_response$"):
                        call()
                out.write_bytes(b"x" * 8193)
                with self.assertRaisesRegex(EngineError, "^AtomLoom: output_limit$"):
                    call()

            async def cancel_and_reuse():
                out.write_bytes(encoded(synthetic()))
                pid.unlink()
                slow.touch()
                client = AsyncEngine(exe, parallelism=1, timeout=10)
                task = asyncio.create_task(client.audit_int_literal_grid(request, incumbent, **PINS))
                try:
                    for _ in range(250):
                        if pid.exists() and pid.read_text():
                            break
                        await asyncio.sleep(.02)
                    else:
                        self.fail("owned child never started")
                    child = int(pid.read_text())
                finally:
                    task.cancel()
                    with self.assertRaises(asyncio.CancelledError):
                        await task
                with self.assertRaises(ProcessLookupError):
                    os.kill(child, 0)
                slow.unlink()
                next_report = await client.audit_int_literal_grid(request, incumbent, **PINS)
                self.assertEqual(next_report.runs, 10)

            asyncio.run(cancel_and_reuse())


if __name__ == "__main__":
    unittest.main()
