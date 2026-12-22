import asyncio
from dataclasses import FrozenInstanceError
from hashlib import sha256
import json
import os
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory
import unittest

from atomloom import AsyncEngine, Engine, EngineError, IntLiteralGridDraft


PINS = {
    "expect_request": "e0ad61e28bf4ac5530baed68eb1b04b18c94d7e05376e2feedad312c7d720b30",
    "expect_file": "32dcb092f147f4aac2abde78c08308fdf25d1d84a95c92cecb454728f4fb46be",
    "expect_incumbent": "8ae1747de6d4b261599865f46c9675ab09eb068c17c09de5f18d2ebfdc93e946",
    "expect_report": "a4303a1f449fc066e5e21add2ac3dabf935b9a1041be788a2210dce71bffadd1",
}
CHOSEN = "d07f0072bacb41c5507154673c0eaec6213dfcff076f619fba39851b90bda7a1"
MIN, MAX = -(1 << 63), (1 << 63) - 1
MANUAL = """loom 1;
formula two_channel_gate;
input x:int64; input y:int64;
let left=logic.greater@1.0.0(a=$inputs.x,b=-1);
let right=logic.greater@1.0.0(a=$inputs.y,b=1);
let pass=logic.and@1.0.0(a=$steps.left,b=$steps.right);
output pass=$steps.pass;
"""


def digest(raw):
    return sha256(raw).hexdigest()


def encode(doc):
    return (json.dumps(doc, separators=(",", ":")) + "\n").encode()


def synthetic():
    return dict(
        schema=1, status="int_literal_grid_draft", incumbent_plan=PINS["expect_incumbent"],
        values=[MIN, MAX], candidate_plan=CHOSEN, formula=dict(
            schema=1, name="fixture", inputs={},
            steps=[dict(id="x", use="fixture.int@1.0.0", with_={})],
            outputs={"y": {"value": MAX}},
        ),
    )


def unwrap(result):
    return asyncio.run(result) if asyncio.iscoroutine(result) else result


@unittest.skipUnless(os.name == "posix", "bounded synchronous local transport")
class IntLiteralGridDraftSDK(unittest.TestCase):
    def test_native_fixture(self):
        binary = os.getenv("ATOMLOOM_GRID_DRAFT_TEST_BIN")
        directory = os.getenv("ATOMLOOM_GRID_DRAFT_TEST_FIXTURE")
        if not binary or not directory:
            self.skipTest("supply the stock CLI and checked-in grid example")
        example = Path(directory)
        request = example / "request.json"
        source = example / "incumbent.loom"
        self.assertEqual(digest(request.read_bytes()), PINS["expect_request"])
        self.assertEqual(digest(source.read_bytes()), PINS["expect_file"])
        with TemporaryDirectory() as work:
            root = Path(work)

            def cli(*args):
                return subprocess.check_output([binary, *args], cwd=root, timeout=10)

            raw = cli("audit-int-literal-grid", str(request), str(source),
                      "--expect-request", PINS["expect_request"],
                      "--expect-file", PINS["expect_file"], "--expect-incumbent", PINS["expect_incumbent"])
            self.assertEqual(digest(raw), PINS["expect_report"])
            trials = json.loads(raw)["trials"]
            self.assertLess(trials[1]["correct"], trials[3]["correct"])
            report = root / "report.json"
            report.write_bytes(raw)
            manual = root / "manual.loom"
            manual.write_text(MANUAL)
            want = json.loads(cli("contract-text", str(manual)))
            stock = cli(
                "draft-int-literal-grid", str(request), str(source), str(report),
                "--expect-request", PINS["expect_request"], "--expect-file", PINS["expect_file"],
                "--expect-report", PINS["expect_report"], "--expect-incumbent", PINS["expect_incumbent"],
                "--first", "-1", "--second", "1",
            )
            self.assertTrue(stock.endswith(b"}}\n"))
            exact_formula = stock.partition(b',"formula":')[2][:-2]
            self.assertEqual(want["plan_hash"], trials[1]["plan_hash"])
            for client in (Engine(binary), AsyncEngine(binary)):
                args = dict(first=-1, second=1, **PINS)
                got = unwrap(client.draft_int_literal_grid(request, source, report, **args))
                self.assertIsInstance(got, IntLiteralGridDraft)
                self.assertEqual((got.values, got.incumbent_plan, got.candidate_plan),
                                 ((-1, 1), PINS["expect_incumbent"], want["plan_hash"]))
                self.assertEqual(got.formula, exact_formula)
                detached = root / "detached.json"
                detached.write_bytes(got.formula)
                self.assertEqual(json.loads(cli("contract", str(detached))), want)
                for key in PINS:
                    with self.subTest(pin=key, client=type(client).__name__):
                        with self.assertRaisesRegex(EngineError, "^AtomLoom: conflict$"):
                            unwrap(client.draft_int_literal_grid(request, source, report, **(args | {key: "0"*64})))

    def test_fake_exact_receipt_and_refusals(self):
        with TemporaryDirectory() as work:
            root = Path(work)
            exe, receipt, marker = (root / name for name in ("fake", "reply", "spawned"))
            paths = tuple(root / name for name in ("request.json", "incumbent.loom", "report.json"))
            argv = [
                "draft-int-literal-grid", *map(str, paths), "--expect-request", PINS["expect_request"],
                "--expect-file", PINS["expect_file"], "--expect-report", PINS["expect_report"],
                "--expect-incumbent", PINS["expect_incumbent"], "--first", str(MIN), "--second", str(MAX),
            ]
            exe.write_text(
                f"#!{sys.executable}\nfrom pathlib import Path\nimport sys\n"
                f"Path({str(marker)!r}).touch()\nassert sys.argv[1:] == {argv!r}\n"
                f"assert sys.stdin.buffer.read() == b''\nsys.stdout.buffer.write(Path({str(receipt)!r}).read_bytes())\n"
            )
            exe.chmod(0o700)

            def wire():
                value = synthetic()
                step = value["formula"]["steps"][0]
                step["with"] = step.pop("with_")
                value["formula"]["outputs"]["literal"] = {"value": "<"}
                return value

            valid = encode(wire()).replace(b'"<"', b'"\\u003c"')
            for client in (Engine(exe), AsyncEngine(exe)):
                def call(*files, **overrides):
                    return unwrap(client.draft_int_literal_grid(
                        *files, **(dict(first=MIN, second=MAX, **PINS) | overrides),
                    ))

                marker.unlink(missing_ok=True)
                for files, change in (
                    (paths, {"first": True}),
                    (paths, {"second": MAX + 1}),
                    (paths, {"expect_report": "bad"}),
                    (("-", *paths[1:]), {}),
                ):
                    with self.assertRaisesRegex(EngineError, "^AtomLoom: invalid_input$"):
                        call(*files, **change)
                self.assertFalse(marker.exists())
                receipt.write_bytes(valid)
                dto = call(*paths)
                self.assertEqual(dto.values, (MIN, MAX))
                self.assertIn(b'"\\u003c"', dto.formula)
                self.assertIn(str(MAX).encode(), dto.formula)
                with self.assertRaises(FrozenInstanceError):
                    dto.formula = b"{}"
                altered = (
                    lambda v: v.update(winner=1),
                    lambda v: v.update(incumbent_plan="0"*64),
                    lambda v: v.update(candidate_plan="invalid"),
                    lambda v: v["values"].reverse(),
                    lambda v: v["formula"]["steps"][0].update(control={}),
                    lambda v: v.update(formula="not an object"),
                )
                for change in altered:
                    value = wire()
                    change(value)
                    receipt.write_bytes(encode(value))
                    with self.assertRaisesRegex(EngineError, "^AtomLoom: invalid_engine_response$"):
                        call(*paths)
                for malformed in (valid[:-1], valid.replace(b'"schema":1', b'"schema":1,"schema":1', 1)):
                    receipt.write_bytes(malformed)
                    with self.assertRaisesRegex(EngineError, "^AtomLoom: invalid_engine_response$"):
                        call(*paths)
                receipt.write_bytes(b"x" * (257 * 1024 + 1))
                with self.assertRaisesRegex(EngineError, "^AtomLoom: output_limit$"):
                    call(*paths)


if __name__ == "__main__":
    unittest.main()
