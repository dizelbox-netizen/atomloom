import asyncio
from hashlib import sha256
import json
import os
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest.mock import AsyncMock, patch

from atomloom import AsyncEngine, Engine, EngineError

BINARY = os.getenv("ATOMLOOM_TEST_BINARY")
LOCK, PLAN, PACK = "a" * 64, "b" * 64, "c" * 64
EXACT = (1 << 63) - 1


class AppInvokeSDKTest(unittest.TestCase):
    def test_fixed_argv_strict_inputs_and_one_output(self):
        a, b = Engine(), AsyncEngine()
        options = {"lock": "lock.json", "lock_sha256": LOCK, "expect_plan": PLAN,
                   "pinned_packs": [("pack.json", PACK)]}
        args = ["app-invoke", str(Path("app.json").absolute()), "POST", "/number",
                "--lock", str(Path("lock.json").absolute()), "--lock-sha256", LOCK,
                "--expect-plan", PLAN, "--pinned-pack", str(Path("pack.json").absolute()), PACK]
        payload = {"n": EXACT}
        wire = b'{"n":9223372036854775807}'
        with patch.object(a, "_call", return_value={"result": EXACT}) as call:
            self.assertEqual(a.app_invoke("app.json", "POST", "/number", payload, **options), {"result": EXACT})
            call.assert_called_once_with(args, strict_json=True, stdin_bytes=wire)
        with patch.object(b, "_local_command", AsyncMock(return_value={"result": EXACT})) as call:
            self.assertEqual(asyncio.run(b.app_invoke("app.json", "POST", "/number", payload, **options)), {"result": EXACT})
            call.assert_awaited_once_with(args, body=wire, strict_json=True)
        with patch.object(a, "_call") as call:
            for method, route, body, opts in (
                ("post", "/number", payload, options), ("POST", "https://wrong.invalid", payload, options),
                ("POST", "/number?q=1", payload, options), ("POST", "/number", {"n": 1.5}, options),
                ("POST", "/number", {"n": 1 << 63}, options),
                ("POST", "/number", payload, dict(options, lock_sha256="A" * 64)),
            ):
                with self.assertRaisesRegex(EngineError, "invalid_input"):
                    a.app_invoke("app.json", method, route, body, **opts)
            with self.assertRaisesRegex(EngineError, "limit"):
                a.app_invoke("app.json", "POST", "/number", {"s": "x" * (256 << 10)}, **options)
            call.assert_not_called()
        with patch.object(a, "_call", return_value={"result": EXACT, "private": "unexpected"}):
            with self.assertRaisesRegex(EngineError, "invalid_engine_response"):
                a.app_invoke("app.json", "POST", "/number", payload, **options)

    @unittest.skipUnless(BINARY, "installed native CLI needed")
    def test_native_locked_invocation_and_conflicts(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            app, lock = root / "manifest.json", root / "lock.json"
            app.write_text(json.dumps({
                "schema": 1, "name": "invoke-test",
                "operations": {"sdk.number@1.0.0": {
                    "schema": 1, "name": "number", "inputs": {"n": "int64"},
                    "steps": [], "outputs": {"result": {"ref": "inputs.n"}, "hidden": {"value": "secret"}},
                }},
                "routes": [{"method": "POST", "path": "/number", "use": "sdk.number@1.0.0",
                            "output": "result", "format": "json"}],
            }), encoding="utf-8")
            locked = subprocess.check_output([BINARY, "app-lock", str(app)], timeout=10)
            lock.write_bytes(locked)
            a, b = Engine(BINARY), AsyncEngine(BINARY)
            route, = a.app_contract(app, lock=lock)["routes"]
            opts = {"lock": lock, "lock_sha256": sha256(locked).hexdigest(), "expect_plan": route["plan_hash"]}
            for exact in (EXACT, -(1 << 63)):
                self.assertEqual(a.app_invoke(app, "POST", "/number", {"n": exact}, **opts), {"result": exact})
                self.assertEqual(asyncio.run(b.app_invoke(app, "POST", "/number", {"n": exact}, **opts)), {"result": exact})
            for changed in (dict(opts, lock_sha256=LOCK), dict(opts, expect_plan=PLAN)):
                with self.assertRaisesRegex(EngineError, "conflict"):
                    a.app_invoke(app, "POST", "/number", {"n": 1}, **changed)
            self.assertEqual(lock.read_bytes(), locked)
            self.assertEqual({path.name for path in root.iterdir()}, {"lock.json", "manifest.json"})
