import asyncio
import hashlib
import json
import os
from pathlib import Path
import sys
from tempfile import TemporaryDirectory
import unittest

from atomloom import AsyncEngine, Engine, EngineError


MANIFEST = "01c48475a69790c41761edcd6cc43b3faf7db172063cecd874842392317b8b5e"
LOCK = "f52ac98a2cea5b42572e8416a80a4180ee6f6867c3eba3a637e438800ebd7f54"
PLAN = "cfaa3a2cca3fb510da0fb26f7b0f1fe722e78d99709ac9a2dc3cf1f683e14f43"


def sha(raw):
    return hashlib.sha256(raw).hexdigest()


def encode(value):
    return (json.dumps(value, separators=(",", ":")) + "\n").encode()


def unwrap(result):
    return asyncio.run(result) if asyncio.iscoroutine(result) else result


def fake_lock():
    return dict(
        schema=1, profile="local-app-v1", manifest_sha256=MANIFEST, pack_sha256=[],
        operations={"local.fixture@1.0.0": PLAN},
        routes=[dict(method="POST", path="/api/run", format="json", output="result",
                     inputs={"n": "int64"}, plan_sha256=PLAN)],
    )


@unittest.skipUnless(os.name == "posix", "existing bounded POSIX sync transport")
class PinnedAppLockSDK(unittest.TestCase):
    def test_native_exact_local_files(self):
        binary = os.getenv("ATOMLOOM_PINNED_APP_LOCK_TEST_BIN")
        fixture = os.getenv("ATOMLOOM_PINNED_APP_LOCK_TEST_FIXTURE")
        if not binary or not fixture:
            self.skipTest("supply stock CLI and checked-in ordered-quantity local app")
        original, checked_lock = (Path(fixture) / name for name in ("app.json", "app.lock.json"))
        source = original.read_bytes()
        exact = checked_lock.read_bytes()
        self.assertEqual((sha(source), sha(exact)), (MANIFEST, LOCK))
        with TemporaryDirectory() as work:
            root = Path(work)
            edited = root / "manifest.json"
            edited.write_bytes(source + b"\n")
            malformed = root / "bad.json"
            malformed.write_bytes(b"not JSON")
            for client in (Engine(binary), AsyncEngine(binary)):
                self.assertEqual(unwrap(client.build_app_lock(original, expect_manifest=MANIFEST)), exact)
                self.assertEqual(
                    unwrap(client.verify_pinned_app_lock(original, checked_lock, expect_manifest=MANIFEST,
                                                         expect_lock=LOCK)),
                    {"status": "unchanged", "changed": []},
                )
                self.assertEqual(
                    unwrap(client.verify_pinned_app_lock(edited, checked_lock, expect_manifest=sha(source+b"\n"),
                                                         expect_lock=LOCK)),
                    {"status": "changed", "changed": ["manifest"]},
                )
                with self.assertRaisesRegex(EngineError, "^AtomLoom: conflict$"):
                    unwrap(client.build_app_lock(malformed, expect_manifest=MANIFEST,
                                                 pinned_packs=((root / "absent.pack", "a"*64),)))
                with self.assertRaisesRegex(EngineError, "^AtomLoom: conflict$"):
                    unwrap(client.verify_pinned_app_lock(root / "absent.json", malformed,
                                                         expect_manifest=MANIFEST, expect_lock=LOCK))
            self.assertEqual(Engine(binary).verify_app_lock(original, checked_lock),
                             {"status": "unchanged", "changed": []})

    def test_fake_wire_and_pre_spawn_refusals(self):
        with TemporaryDirectory() as work:
            root = Path(work)
            exe, receipt, marker, manifest, lock = (
                root / name for name in ("fake", "receipt", "spawned", "manifest", "lock")
            )
            build = ["app-lock", str(manifest), "--expect-manifest", MANIFEST]
            compare = ["verify-app-lock", str(manifest), "--lock", str(lock),
                       "--expect-manifest", MANIFEST, "--expect-lock", LOCK]
            exe.write_text(
                f"#!{sys.executable}\nfrom pathlib import Path\nimport sys\n"
                f"Path({str(marker)!r}).touch()\nassert sys.argv[1:] in ({build!r}, {compare!r})\n"
                f"assert sys.stdin.buffer.read() == b''\nsys.stdout.buffer.write(Path({str(receipt)!r}).read_bytes())\n",
                encoding="utf-8",
            )
            exe.chmod(0o700)
            for client in (Engine(exe), AsyncEngine(exe)):
                def make():
                    return unwrap(client.build_app_lock(manifest, expect_manifest=MANIFEST))

                def verify():
                    return unwrap(client.verify_pinned_app_lock(manifest, lock, expect_manifest=MANIFEST,
                                                                expect_lock=LOCK))

                marker.unlink(missing_ok=True)
                with self.assertRaisesRegex(EngineError, "^AtomLoom: invalid_input$"):
                    unwrap(client.build_app_lock("-", expect_manifest=MANIFEST))
                with self.assertRaisesRegex(EngineError, "^AtomLoom: invalid_input$"):
                    unwrap(client.verify_pinned_app_lock(manifest, lock, expect_manifest=MANIFEST,
                                                         expect_lock="malformed"))
                self.assertFalse(marker.exists())
                valid = encode(fake_lock())
                receipt.write_bytes(valid)
                self.assertEqual(make(), valid)
                for wrong in (
                    encode(fake_lock() | {"manifest_sha256": "0"*64}),
                    encode(fake_lock() | {"pack_sha256": ["0"*64]}),
                    encode(fake_lock() | {"schema": True}),
                    valid.replace(PLAN.encode(), b"0"*64, 1),
                    valid.replace(b'"int64"', b'"bogus"'),
                    valid.replace(b'"/api/run"', b'"//bad"'),
                    valid.replace(b'"schema":1', b'"schema":1,"schema":1'),
                    valid[:-1],
                ):
                    receipt.write_bytes(wrong)
                    with self.assertRaisesRegex(EngineError, "^AtomLoom: invalid_engine_response$"):
                        make()
                receipt.write_bytes(b"x" * ((256 << 10) + 1))
                with self.assertRaisesRegex(EngineError, "^AtomLoom: output_limit$"):
                    make()
                receipt.write_bytes(encode(dict(status="changed", changed=["manifest", "routes"])))
                self.assertEqual(verify(), {"status": "changed", "changed": ["manifest", "routes"]})
                for changed in (["routes", "manifest"], ["manifest", "manifest"], ["secret"], []):
                    receipt.write_bytes(encode(dict(status="changed", changed=changed)))
                    with self.assertRaisesRegex(EngineError, "^AtomLoom: invalid_engine_response$"):
                        verify()


if __name__ == "__main__":
    unittest.main()
