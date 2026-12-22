import asyncio
from hashlib import sha256
import json
import os
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory
import unittest
from unittest.mock import patch

from atomloom import AsyncEngine, Engine, EngineError


ROUTE = "/api/amount"
INNER = "local.details@1.0.0"
OUTER = "local.amount@1.0.0"
SAMPLE = b'{\r\n "n": -9223372036854775808\r\n}\r\n'


def digest(raw):
    return sha256(raw).hexdigest()


def json_bytes(doc):
    return (json.dumps(doc, ensure_ascii=False, separators=(",", ":")) + "\n").encode()


def unwrap(value):
    return asyncio.run(value) if asyncio.iscoroutine(value) else value


def flat(name, inputs, steps, outputs):
    return dict(schema=1, name=name, inputs=inputs, steps=steps, outputs=outputs)


def step(id_, use, **bindings):
    return {"id": id_, "use": use, "with": bindings}


def manifest():
    def ref(value):
        return {"ref": value}

    def literal(value):
        return {"value": value}

    inner = flat("detail", {"n":"int64"}, [
        step("n", "integer.add@1.0.0", left=ref("inputs.n"), right=literal(0)),
    ], {"n": ref("steps.n"), "label": literal("Локальный образец")})
    main = flat("amount", {"n":"int64"}, [
        step("details", INNER, n=ref("inputs.n")),
        step("value", "object.get_int64@1.0.0", object=ref("steps.details"), field=literal("n")),
    ], {"result": ref("steps.value")})
    unused = flat("unused", {}, [], {"value":literal("unreachable")})
    return dict(schema=1, name="locked-reverse", operations={INNER:inner, OUTER:main, "local.unused@1.0.0":unused},
                routes=[dict(method="POST", path=ROUTE, use=OUTER, format="json", output="result")])


@unittest.skipUnless(os.name == "posix", "bounded sync pipe requires POSIX")
class AppRouteWorkspaceSDK(unittest.TestCase):
    def test_native_no_dispatch(self):
        binary_env = os.getenv("ATOMLOOM_APP_ROUTE_WORKSPACE_TEST_BIN")
        if not binary_env:
            self.skipTest("supply stock local CLI")
        binary = str(Path(binary_env).resolve(strict=True))
        with TemporaryDirectory() as tmp:
            root = Path(tmp)
            app, lock, workspace, edited = (root / f for f in ("app.json","lock.json","ws.json","edited.json"))
            source = json_bytes(manifest())
            app.write_bytes(source)
            edited.write_bytes(source+b"\n")

            def cli(*args, body=b""):
                result = subprocess.run(
                    [binary, *args], cwd=root, env={"PATH":"/usr/bin:/bin", "HOME":tmp},
                    input=body, capture_output=True, timeout=10,
                )
                self.assertEqual(result.returncode, 0, result.stderr)
                self.assertFalse(result.stderr)
                return result.stdout

            lock_bytes = cli("app-lock", str(app), "--expect-manifest", digest(source))
            lock.write_bytes(lock_bytes)
            plan = json.loads(lock_bytes)["routes"][0]["plan_sha256"]
            opts = dict(lock=lock, lock_sha256=digest(lock_bytes), expect_plan=plan)
            args = [str(app), "POST", ROUTE, "--lock", str(lock), "--lock-sha256",
                    opts["lock_sha256"], "--expect-plan", plan]
            expected = cli("app-route-workspace", *args, body=SAMPLE)
            doc = json.loads(expected)
            self.assertEqual(doc["inputs"].encode(), SAMPLE)
            formula = json.loads(doc["formula"])
            self.assertEqual(set(formula["definitions"]), {INNER})
            self.assertIn("Локальный образец", doc["formula"])
            self.assertNotIn("unreachable", doc["formula"])
            for engine in (Engine(binary), AsyncEngine(binary)):
                result = unwrap(engine.export_app_route_workspace(app, ROUTE, SAMPLE, **opts))
                self.assertEqual(result, expected)
                workspace.write_bytes(result)
                checked = cli("check-workspace", str(workspace), "--expect-workspace", digest(result))
                self.assertEqual(json.loads(checked)["plan_hash"], plan)
                for chosen, update in ((app, {"lock_sha256":"0"*64}), (app, {"expect_plan":"0"*64}), (edited, {})):
                    large = SAMPLE + b" " * ((256 << 10) - len(SAMPLE))
                    with self.assertRaisesRegex(EngineError, "^AtomLoom: conflict$"):
                        unwrap(engine.export_app_route_workspace(chosen, ROUTE, large, **(opts | update)))
                with self.assertRaisesRegex(EngineError, "^AtomLoom: policy_denied$"):
                    unwrap(engine.export_app_route_workspace(app, "/missing", SAMPLE, **opts))

    def test_sync_platform_guard_before_spawn(self):
        from atomloom._bounded_cli import read_process

        with patch("atomloom._bounded_cli.os.name", "nt"), patch("atomloom._bounded_cli.subprocess.Popen") as spawn:
            with self.assertRaisesRegex(EngineError, "^AtomLoom: policy_denied$"):
                read_process("not-used", [], 1, stdout_limit=1024, stdin_bytes=b"{}")
            spawn.assert_not_called()

    def test_mock_pipes_exact_and_refusal(self):
        with TemporaryDirectory() as tmp:
            root = Path(tmp)
            app, lock, exe, wire, sample_file, marker, mode = (
                root / f for f in ("app","lock","fake","reply","sample","started","mode")
            )
            sample = SAMPLE + b" " * ((200 << 10) - len(SAMPLE))
            sample_file.write_bytes(sample)
            opts = dict(lock=lock, lock_sha256="a"*64, expect_plan="b"*64)
            argv = ["app-route-workspace",str(app),"POST",ROUTE,"--lock",str(lock),
                    "--lock-sha256",opts["lock_sha256"],"--expect-plan",opts["expect_plan"]]
            exe.write_text(
                f"#!{sys.executable}\nfrom pathlib import Path\nimport sys\n"
                f"Path({str(marker)!r}).touch()\nassert sys.argv[1:] == {argv!r}\n"
                f"mode=Path({str(mode)!r}).read_text()\n"
                'if mode=="stale":\n sys.stderr.write(\'{"code":"conflict"}\\n\');sys.exit(1)\n'
                f"raw=Path({str(wire)!r}).read_bytes()\n"
                # Fill stdout beyond pipe capacity *before* consuming stdin.
                "sys.stdout.buffer.write(raw);sys.stdout.buffer.flush()\n"
                f"assert sys.stdin.buffer.read()==Path({str(sample_file)!r}).read_bytes()\n",
                encoding="utf-8",
            )
            exe.chmod(0o700)
            formula = flat("standalone", {"n":"int64"}, [], {"result":{"ref":"inputs.n"}})
            response = dict(format="atomloom.studio.workspace", version=1,
                            formula=json_bytes(formula).decode(), inputs=sample.decode())
            exact = json_bytes(response)
            for engine in (Engine(exe), AsyncEngine(exe, parallelism=1)):
                def call(value=sample):
                    return unwrap(engine.export_app_route_workspace(app, ROUTE, value, **opts))
                marker.unlink(missing_ok=True)
                for invalid in (b"", b"[]", b'{"n":1,"n":2}', b'{"n":1.0}', b"\xff"):
                    with self.assertRaisesRegex(EngineError, "^AtomLoom: invalid_input$"):
                        call(invalid)
                with self.assertRaisesRegex(EngineError, "^AtomLoom: limit$"):
                    call(b" " * ((256 << 10) + 1))
                self.assertFalse(marker.exists())
                mode.write_text("stale")
                with self.assertRaisesRegex(EngineError, "^AtomLoom: conflict$"):
                    call()
                mode.write_text("success")
                wire.write_bytes(exact)
                self.assertEqual(call(), exact)
                for wrong in (json_bytes(response | {"inputs": SAMPLE.decode()}),
                              json_bytes(response | {"extra":"ignored"}),
                              json_bytes(response | {"formula":'{"schema":1,"entry":{}}'}),
                              exact[:-1]):
                    wire.write_bytes(wrong)
                    with self.assertRaisesRegex(EngineError, "^AtomLoom: invalid_engine_response$"):
                        call()
                wire.write_bytes(b"x" * ((1 << 20) + 257))
                with self.assertRaisesRegex(EngineError, "^AtomLoom: output_limit$"):
                    call()


if __name__ == "__main__":
    unittest.main()
