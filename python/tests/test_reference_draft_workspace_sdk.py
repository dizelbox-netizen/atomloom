import asyncio
from hashlib import sha256
import importlib.util
import json
import os
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory
import unittest

from atomloom import AsyncEngine, Engine, EngineError
from atomloom._draft_workspace import DRAFT_WORKSPACE_LIMIT

BINARY = os.getenv("ATOMLOOM_TEST_BINARY")
ROOT = Path(__file__).resolve().parents[2]
FIXTURE = ROOT / "examples/runtime-procedural-replay"


def digest(raw):
    return sha256(raw).hexdigest()


def encode(value):
    return (json.dumps(value, separators=(",", ":")) + "\n").encode()


def unwrap(value):
    return asyncio.run(value) if asyncio.iscoroutine(value) else value


@unittest.skipUnless(os.name == "posix", "existing bounded sync local transport")
class ReferenceDraftWorkspaceSDK(unittest.TestCase):
    @unittest.skipUnless(BINARY, "supply the built stock CLI")
    def test_native_exact_reference_workspace(self):
        binary = Path(BINARY).resolve(strict=True)
        spec = importlib.util.spec_from_file_location("reviewed_procedural_fixture", FIXTURE / "replay.py")
        fixture = importlib.util.module_from_spec(spec)
        sys.modules[spec.name] = fixture
        spec.loader.exec_module(fixture)
        with TemporaryDirectory(prefix="al-reference-workspace-sdk-") as tmp:
            root = Path(tmp)
            observed = fixture.run(binary, root)
            self.assertTrue(observed["wrong_fresh_rejected"])
            artifact = root / "pinned-reference.json"
            fresh = FIXTURE / "fresh.json"
            review = json.loads((FIXTURE / "review.json").read_bytes())
            sample = root / "typed-overflow-sample.json"
            # This is a valid Money/int64 input with a result that would
            # overflow if the editor sample were executed. Never run it.
            sample.write_bytes(
                b'{\r\n "before":{"currency":"USD","minor":9223372036854775807},'
                b'"after":{"currency":"USD","minor":0},"units":2\r\n}\r\n'
            )
            original = {p: p.read_bytes() for p in (artifact, fresh, sample)}
            pins = dict(expect_artifact=digest(original[artifact]), expect_fresh=review["fresh_sha256"],
                        expect_sample=digest(original[sample]), expect_plan=review["plan_sha256"])
            argv = [binary, "reference-draft-workspace", artifact, pins["expect_artifact"],
                    fresh, pins["expect_fresh"], sample, pins["expect_sample"],
                    "--expect-plan", pins["expect_plan"]]
            native = subprocess.run(argv, capture_output=True, check=True, timeout=15)
            self.assertFalse(native.stderr)
            expected = native.stdout
            workspace = json.loads(expected)
            self.assertEqual(json.loads(workspace["formula"]),
                             json.loads((FIXTURE / "reviewed-formula.json").read_bytes()))
            self.assertEqual(workspace["inputs"].encode(), original[sample])
            self.assertEqual(json.loads(workspace["inputs"])["before"]["minor"], (1 << 63) - 1)
            output = root / "explicitly-saved-workspace.json"
            wrong = root / "wrong-fresh.json"  # fixture already checked its wrong oracle
            legacy = root / "legacy-schema1-artifact.json"
            subprocess.run([binary, "freeze-reference-draft", root / "contract.json",
                            root / "reviewed-traces.json", root / "calibration.json",
                            "--out", legacy], check=True, capture_output=True, timeout=15)
            self.assertEqual(json.loads(legacy.read_bytes())["schema"], 1)
            for client in (Engine(binary), AsyncEngine(binary)):
                def call(a=artifact, f=fresh, m=sample, **override):
                    return unwrap(client.reference_draft_workspace(a, f, m, **(pins | override)))

                result = call()
                self.assertIs(type(result), bytes)
                self.assertEqual(result, expected)
                output.write_bytes(result)  # caller chooses to save, SDK never does
                checked = unwrap(client.check_workspace(output, expect_workspace=digest(result)))
                self.assertEqual(checked["plan_hash"], pins["expect_plan"])
                for key in pins:
                    with self.subTest(engine=type(client).__name__, pin=key):
                        with self.assertRaisesRegex(EngineError, "^AtomLoom: conflict$"):
                            call(**{key: "0" * 64})
                with self.assertRaisesRegex(EngineError, "^AtomLoom: invalid_input$"):
                    call(f=wrong, expect_fresh=digest(wrong.read_bytes()))
                missing = root / "never-opened.json"
                # Stale artifact and wrong fresh oracle must be refused
                # before the absent sample can be opened.
                with self.assertRaisesRegex(EngineError, "^AtomLoom: conflict$"):
                    call(m=missing, expect_artifact="0" * 64)
                with self.assertRaisesRegex(EngineError, "^AtomLoom: invalid_input$"):
                    call(f=wrong, m=missing, expect_fresh=digest(wrong.read_bytes()))
                with self.assertRaisesRegex(EngineError, "^AtomLoom: source_unavailable$"):
                    call(m=missing)
                with self.assertRaisesRegex(EngineError, "^AtomLoom: policy_denied$"):
                    call(a=legacy, expect_artifact=digest(legacy.read_bytes()))
                self.assertEqual({p: p.read_bytes() for p in original}, original)
            self.assertFalse(missing.exists())

    def test_transport_shape_pins_no_preopen_no_retry_and_cancellation(self):
        formula = ('{"schema":1,"name":"reference_draft","inputs":{"n":"int64"},'
                   '"steps":[],"outputs":{"n":{"ref":"inputs.n"}}}')
        sample = b'{"n":9223372036854775807}\r\n'
        valid = dict(format="atomloom.studio.workspace", version=1, formula=formula, inputs=sample.decode())
        exact = encode(valid)
        pins = dict(expect_artifact="a" * 64, expect_fresh="b" * 64,
                    expect_sample=digest(sample), expect_plan="c" * 64)
        with TemporaryDirectory(prefix="al-reference-workspace-transport-") as tmp:
            root = Path(tmp)
            artifact, fresh, editor, exe, out, log, slow, err = (
                root / name for name in ("artifact", "fresh", "sample", "fake", "reply", "calls", "slow", "error")
            )
            argv = ["reference-draft-workspace", str(artifact), pins["expect_artifact"],
                    str(fresh), pins["expect_fresh"], str(editor), pins["expect_sample"],
                    "--expect-plan", pins["expect_plan"]]
            exe.write_text(
                f"#!{sys.executable}\nimport os,sys,time\nfrom pathlib import Path\n"
                f"with Path({str(log)!r}).open('a') as f: f.write(str(os.getpid())+'\\n')\n"
                f"assert sys.argv[1:] == {argv!r}\nassert sys.stdin.buffer.read() == b''\n"
                f"if Path({str(slow)!r}).exists(): time.sleep(60)\n"
                f"if Path({str(err)!r}).exists():\n"
                f" sys.stderr.buffer.write(Path({str(err)!r}).read_bytes()); sys.exit(1)\n"
                f"sys.stdout.buffer.write(Path({str(out)!r}).read_bytes())\n", encoding="utf-8",
            )
            exe.chmod(0o700)
            for client in (Engine(exe), AsyncEngine(exe, parallelism=1)):
                def call(a=artifact, f=fresh, m=editor, **override):
                    return unwrap(client.reference_draft_workspace(a, f, m, **(pins | override)))

                log.unlink(missing_ok=True)
                for key in pins:
                    with self.assertRaisesRegex(EngineError, "^AtomLoom: invalid_input$"):
                        call(**{key: "A" * 64})
                for args in (("-", fresh, editor), (artifact, "--fresh", editor),
                             (artifact, fresh, b"bytes-path"), (artifact, fresh, "a\x00b")):
                    with self.assertRaisesRegex(EngineError, "^AtomLoom: invalid_input$"):
                        call(*args)
                self.assertFalse(log.exists())
                out.write_bytes(exact)
                self.assertEqual(call(), exact)
                self.assertEqual(len(log.read_text().splitlines()), 1)
                self.assertFalse(artifact.exists() or fresh.exists() or editor.exists())
                wrongs = (
                    encode(valid | {"version": True}),
                    encode(valid | {"plan_sha256": pins["expect_plan"]}),
                    encode(valid | {"format": "other"}),
                    encode(valid | {"formula": '{"schema":1}'}),
                    encode(valid | {"formula": formula.replace('"schema":1','"schema":1,"schema":1')}),
                    encode(valid | {"formula": formula.replace('"ref":"inputs.n"','"value":1.5')}),
                    encode(valid | {"formula": formula + " " * (64 << 10)}),
                    encode(valid | {"inputs": sample.decode().replace("\r\n", "\n")}),
                    encode(valid | {"inputs": '{"n":1}'}),
                    exact[:-1], exact.replace(b'"version":1', b'"version":1,"version":1'),
                )
                for wrong in wrongs:
                    previous = len(log.read_text().splitlines())
                    out.write_bytes(wrong)
                    with self.assertRaisesRegex(EngineError, "^AtomLoom: invalid_engine_response$"):
                        call()
                    self.assertEqual(len(log.read_text().splitlines()), previous + 1)
                out.write_bytes(b"x" * (DRAFT_WORKSPACE_LIMIT + 1))
                with self.assertRaisesRegex(EngineError, "^AtomLoom: output_limit$"):
                    call()
                for code in ("conflict", "policy_denied", "invalid_input"):
                    previous = len(log.read_text().splitlines())
                    err.write_bytes(encode({"code": code, "message": "private failure", "node": "secret"}))
                    with self.assertRaisesRegex(EngineError, f"^AtomLoom: {code}$"):
                        call()
                    self.assertEqual(len(log.read_text().splitlines()), previous + 1)
                err.unlink()

            async def cancellation():
                client = AsyncEngine(exe, parallelism=1, timeout=10)
                out.write_bytes(exact)
                log.unlink()
                slow.touch()
                task = asyncio.create_task(client.reference_draft_workspace(artifact, fresh, editor, **pins))
                try:
                    for _ in range(250):
                        if log.exists() and log.read_text().strip():
                            break
                        await asyncio.sleep(.02)
                    else:
                        self.fail("owned subprocess did not start")
                    child = int(log.read_text().strip())
                finally:
                    task.cancel()
                    with self.assertRaises(asyncio.CancelledError):
                        await task
                with self.assertRaises(ProcessLookupError):
                    os.kill(child, 0)
                self.assertEqual(len(log.read_text().splitlines()), 1)
                slow.unlink()
                self.assertEqual(await client.reference_draft_workspace(artifact, fresh, editor, **pins), exact)
                self.assertEqual(len(log.read_text().splitlines()), 2)

            asyncio.run(cancellation())


if __name__ == "__main__":
    unittest.main()
