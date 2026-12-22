import asyncio
from hashlib import sha256
import json
import os
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory
import unittest

from atomloom import AsyncEngine, Engine, EngineError


SOURCE = """loom 1; formula workspace_exact;
input payload:object;
let pick=object.get_int64@1.0.0(object=$inputs.payload,field="id");
output id=$steps.pick;
"""
SAMPLE = b'{\r\n "payload":{"id":-9223372036854775808,"nested":[9223372036854775807,false]}\r\n}\r\n'


def sha(raw):
    return sha256(raw).hexdigest()


def encode(value):
    return (json.dumps(value, separators=(",", ":")) + "\n").encode()


def unwrap(result):
    return asyncio.run(result) if asyncio.iscoroutine(result) else result


@unittest.skipUnless(os.name == "posix", "existing bounded sync local transport")
class DraftWorkspaceSDK(unittest.TestCase):
    def test_native_exact_workspace(self):
        binary_raw = os.getenv("ATOMLOOM_DRAFT_WORKSPACE_TEST_BIN")
        if not binary_raw:
            self.skipTest("supply the built stock CLI")
        binary = str(Path(binary_raw).resolve(strict=True))
        with TemporaryDirectory() as work:
            root = Path(work)

            def cli(*args):
                return subprocess.check_output([binary, *args], cwd=root, timeout=10)

            authored, formula, inputs = (root / name for name in ("source.loom", "candidate.json", "sample.json"))
            authored.write_text(SOURCE, encoding="utf-8")
            document = cli("compile-text", str(authored))
            formula.write_bytes(document)
            inputs.write_bytes(SAMPLE)
            contract = json.loads(cli("contract", str(formula)))
            pins = dict(expect_file=sha(document), expect_plan=contract["plan_hash"], expect_inputs=sha(SAMPLE))
            good = cli(
                "draft-workspace", str(formula), str(inputs), "--expect-file", pins["expect_file"],
                "--expect-plan", pins["expect_plan"], "--expect-inputs", pins["expect_inputs"],
            )
            output = root / "workspace.json"
            for client in (Engine(binary), AsyncEngine(binary)):
                result = unwrap(client.draft_workspace(formula, inputs, **pins))
                self.assertIs(type(result), bytes)
                self.assertEqual(result, good)
                workspace = json.loads(result)
                self.assertEqual(workspace["formula"].encode(), document)
                self.assertEqual(workspace["inputs"].encode(), SAMPLE)
                output.write_bytes(result)
                checked = json.loads(cli("check-workspace", str(output), "--expect-workspace", sha(result)))
                self.assertEqual(checked, contract)
                for pin in pins:
                    with self.subTest(pin=pin, engine=type(client).__name__):
                        with self.assertRaisesRegex(EngineError, "^AtomLoom: conflict$"):
                            unwrap(client.draft_workspace(formula, inputs, **(pins | {pin: "0" * 64})))

    def test_fake_tampering_and_owned_cancel(self):
        exact_formula = (
            b'{"schema":1,"name":"fixture","inputs":{"payload":"object"},'
            b'"steps":[],"outputs":{"constant":{"value":0}}}\n'
        )
        valid = dict(format="atomloom.studio.workspace", version=1,
                     formula=exact_formula.decode(), inputs=SAMPLE.decode())
        pins = dict(expect_file=sha(exact_formula), expect_plan="a" * 64, expect_inputs=sha(SAMPLE))
        with TemporaryDirectory() as work:
            root = Path(work)
            formula, inputs, exe, out, pid, slow = (
                root / name for name in ("formula", "sample", "fake", "reply", "pid", "slow")
            )
            argv = ["draft-workspace", str(formula), str(inputs), "--expect-file", pins["expect_file"],
                    "--expect-plan", pins["expect_plan"], "--expect-inputs", pins["expect_inputs"]]
            exe.write_text(
                f"#!{sys.executable}\nimport os,sys,time\nfrom pathlib import Path\n"
                f"Path({str(pid)!r}).write_text(str(os.getpid()))\nassert sys.argv[1:] == {argv!r}\n"
                f"assert sys.stdin.buffer.read() == b''\n"
                f"if Path({str(slow)!r}).exists(): time.sleep(60)\n"
                f"sys.stdout.buffer.write(Path({str(out)!r}).read_bytes())\n", encoding="utf-8",
            )
            exe.chmod(0o700)
            exact = encode(valid)
            for client in (Engine(exe), AsyncEngine(exe, parallelism=1)):
                def call(source=formula, **override):
                    return unwrap(client.draft_workspace(source, inputs, **(pins | override)))

                pid.unlink(missing_ok=True)
                with self.assertRaisesRegex(EngineError, "^AtomLoom: invalid_input$"):
                    call(expect_plan="bad")
                with self.assertRaisesRegex(EngineError, "^AtomLoom: invalid_input$"):
                    call("-")
                self.assertFalse(pid.exists())
                out.write_bytes(exact)
                # Both file paths deliberately do not exist: only the child
                # could open them, while the SDK verifies digest from receipt.
                self.assertEqual(call(), exact)
                for wrong in (
                    encode(valid | {"version": True}),
                    encode(valid | {"plan_hash": pins["expect_plan"]}),
                    encode(valid | {"inputs": SAMPLE.decode().replace("\r\n", "\n")}),
                    encode(valid | {"formula": exact_formula.decode().rstrip("\n")}),
                    encode(valid | {"inputs": '{"payload":{"id":1}}'}),
                    exact[:-1],
                    exact.replace(b'"version":1', b'"version":1,"version":1'),
                ):
                    out.write_bytes(wrong)
                    with self.assertRaisesRegex(EngineError, "^AtomLoom: invalid_engine_response$"):
                        call()
                out.write_bytes(b"x" * ((1 << 20) + 257))
                with self.assertRaisesRegex(EngineError, "^AtomLoom: output_limit$"):
                    call()

            async def cancellation():
                client = AsyncEngine(exe, parallelism=1, timeout=10)
                out.write_bytes(exact)
                pid.unlink()
                slow.touch()
                task = asyncio.create_task(client.draft_workspace(formula, inputs, **pins))
                try:
                    for _ in range(250):
                        if pid.exists() and pid.read_text():
                            break
                        await asyncio.sleep(.02)
                    else:
                        self.fail("owned subprocess did not start")
                    child = int(pid.read_text())
                finally:
                    task.cancel()
                    with self.assertRaises(asyncio.CancelledError):
                        await task
                with self.assertRaises(ProcessLookupError):
                    os.kill(child, 0)
                slow.unlink()
                self.assertEqual(await client.draft_workspace(formula, inputs, **pins), exact)

            asyncio.run(cancellation())


if __name__ == "__main__":
    unittest.main()
