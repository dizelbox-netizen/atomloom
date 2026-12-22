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


PIN = "a" * 64
PLAN = "b" * 64
MIN, MAX = -(1 << 63), (1 << 63) - 1


def encode(value):
    return (json.dumps(value, separators=(",", ":")) + "\n").encode()


def integer(nullable=False):
    return {"type": ["integer", "null"] if nullable else "integer", "format": "int64",
            "minimum": MIN, "maximum": MAX}


def closed(**properties):
    return dict(type="object", additionalProperties=False, required=sorted(properties), properties=properties)


def document(ids=False):
    plan = {"x-atomloom-plan-sha256": PLAN}
    success = lambda media, schema: {
        "200": dict(description="Successful route result", content={media: {"schema": schema}})
    }
    get = dict(
        plan, responses=success("text/plain", {"type": "string"}),
        parameters=[dict(name="n", required=True, schema=integer(), **{"in": "query"})],
    )
    records = dict(type="array", maxItems=2, items=closed(x=integer()))
    post = dict(
        plan, responses=success("application/json", closed(id=integer(True), rows=records)),
        requestBody=dict(required=True, content={"application/json":{"schema":closed(items=records)}}),
    )
    if ids:
        get["operationId"] = "get_root_" + "0" * 32
        post["operationId"] = "post_root_" + "1" * 32
    return dict(openapi="3.1.0", info={"title":"fixture","version":"1"}, paths={"/":{"get":get,"post":post}})


def unwrap(result):
    return asyncio.run(result) if asyncio.iscoroutine(result) else result


@unittest.skipUnless(os.name == "posix", "existing sync POSIX pipe collection")
class AppOpenAPISDK(unittest.TestCase):
    def test_native_checked_in_app(self):
        binary = os.getenv("ATOMLOOM_APP_OPENAPI_TEST_BIN")
        fixture = os.getenv("ATOMLOOM_APP_OPENAPI_TEST_FIXTURE")
        if not binary or not fixture:
            self.skipTest("supply the stock CLI and ordered-quantity local API fixture")
        binary = str(Path(binary).resolve(strict=True))
        manifest, lock, golden = (Path(fixture).resolve(strict=True) / name
                                  for name in ("app.json", "app.lock.json", "openapi.json"))
        source, prior, expected = (path.read_bytes() for path in (manifest, lock, golden))
        manifest_pin = "01c48475a69790c41761edcd6cc43b3faf7db172063cecd874842392317b8b5e"
        lock_pin = "f52ac98a2cea5b42572e8416a80a4180ee6f6867c3eba3a637e438800ebd7f54"
        golden_pin = "a8cb9e4062f841ad1ebda9ccbd161dbad56d72e0b2ca55c84061bb0e8b31ee9c"
        self.assertEqual(tuple(sha256(raw).hexdigest() for raw in (source, prior, expected)),
                         (manifest_pin, lock_pin, golden_pin))

        with TemporaryDirectory() as work:
            root = Path(work)
            edited_manifest, edited_lock = root / "edited.json", root / "edited.lock.json"
            edited_manifest.write_bytes(source + b"\n")
            edited_lock.write_bytes(prior + b"\n")

            def direct(ids):
                command = [binary, "app-openapi", str(manifest), "--lock", str(lock),
                           "--lock-sha256", lock_pin]
                if ids:
                    command.append("--operation-ids")
                audited = subprocess.run(
                    command, cwd=root, env={"PATH": "/usr/bin:/bin", "HOME": work},
                    stdin=subprocess.DEVNULL, capture_output=True, timeout=10,
                )
                self.assertEqual(audited.returncode, 0)
                self.assertFalse(audited.stderr)
                return audited.stdout

            default, ids_raw = direct(False), direct(True)
            self.assertEqual(default, expected)
            ids_doc = json.loads(ids_raw)
            operation_id = ids_doc["paths"]["/api/run"]["post"].pop("operationId")
            expected_suffix = sha256(b"atomloom/openapi-operation-id/v1\0POST\0/api/run").hexdigest()[:32]
            self.assertEqual(operation_id, "post_api_run_" + expected_suffix)
            self.assertEqual(ids_doc, json.loads(expected))
            for client in (Engine(binary), AsyncEngine(binary, parallelism=1)):
                for ids, golden_bytes in ((False, default), (True, ids_raw)):
                    with self.subTest(engine=type(client).__name__, operation_ids=ids):
                        self.assertEqual(
                            unwrap(client.export_app_openapi(manifest, lock, expect_lock=lock_pin, operation_ids=ids)),
                            golden_bytes,
                        )
                        for app, lock_path, expected_pin in (
                            (manifest, lock, "0" * 64),
                            (root / "must-not-open.json", edited_lock, lock_pin),
                            (edited_manifest, lock, lock_pin),
                        ):
                            with self.assertRaisesRegex(EngineError, "^AtomLoom: conflict$"):
                                unwrap(client.export_app_openapi(app, lock_path, expect_lock=expected_pin,
                                                                 operation_ids=ids))

    def test_mock_exact_stock_profile(self):
        with TemporaryDirectory() as work:
            root = Path(work)
            exe, reply, marker = (root / name for name in ("fake", "reply", "spawned"))
            manifest, lock, pack = (root / name for name in ("app.json", "lock.json", "fixture.pack"))
            cmd = ["app-openapi", str(manifest), "--lock", str(lock), "--lock-sha256", PIN]
            with_ids = cmd + ["--operation-ids", "--pinned-pack", str(pack), PLAN]
            exe.write_text(
                f"#!{sys.executable}\nfrom pathlib import Path\nimport sys\n"
                f"Path({str(marker)!r}).touch()\nassert sys.argv[1:] in ({cmd!r}, {with_ids!r})\n"
                f"assert sys.stdin.buffer.read() == b''\nsys.stdout.buffer.write(Path({str(reply)!r}).read_bytes())\n",
                encoding="utf-8",
            )
            exe.chmod(0o700)
            for client in (Engine(exe), AsyncEngine(exe, parallelism=1)):
                def call(**overrides):
                    return unwrap(client.export_app_openapi(manifest, lock, **(dict(expect_lock=PIN) | overrides)))

                marker.unlink(missing_ok=True)
                for invalid in ({"expect_lock": "bad"}, {"operation_ids": 1}, {"pinned_packs": ((pack, "bad"),)}):
                    with self.assertRaisesRegex(EngineError, "^AtomLoom: invalid_input$"):
                        call(**invalid)
                self.assertFalse(marker.exists())

                exact = encode(document())
                reply.write_bytes(exact)
                self.assertEqual(call(), exact)
                self.assertIn(str(MIN).encode(), exact)
                self.assertIn(str(MAX).encode(), exact)
                ids_exact = encode(document(True))
                reply.write_bytes(ids_exact)
                self.assertEqual(call(operation_ids=True, pinned_packs=((pack, PLAN),)), ids_exact)
                def post(v):
                    return v["paths"]["/"]["post"]
                for change in (
                    lambda v: v.update(servers=[{"url":"https://invalid.invalid"}]),
                    lambda v: v["paths"].update({"/bad//route": {"post": post(v)}}),
                    lambda v: post(v).update({"x-atomloom-plan-sha256": "bad"}),
                    lambda v: post(v)["requestBody"].update(required=1),
                    lambda v: post(v)["requestBody"]["content"]["application/json"].update(schema={"$ref":"ignored"}),
                    lambda v: post(v)["responses"]["200"].update(description="unexpected"),
                    lambda v: post(v)["responses"]["200"]["content"]["application/json"]["schema"]["properties"]["id"].update(maximum=MAX-1),
                    lambda v: v["paths"]["/"]["get"]["parameters"].append(v["paths"]["/"]["get"]["parameters"][0]),
                ):
                    value = document()
                    change(value)
                    reply.write_bytes(encode(value))
                    with self.assertRaisesRegex(EngineError, "^AtomLoom: invalid_engine_response$"):
                        call()
                for malformed in (ids_exact, exact[:-1], exact.replace(b'"openapi":"3.1.0"', b'"openapi":"3.1.0","openapi":"3.1.0"')):
                    reply.write_bytes(malformed)
                    with self.assertRaisesRegex(EngineError, "^AtomLoom: invalid_engine_response$"):
                        call()
                reply.write_bytes(b"x" * ((4 << 20)+1))
                with self.assertRaisesRegex(EngineError, "^AtomLoom: output_limit$"):
                    call()


if __name__ == "__main__":
    unittest.main()
