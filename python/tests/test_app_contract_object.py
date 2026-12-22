"""Closed AppHost v4 shape: strict decode, native lock, and SDK-only review check."""

import asyncio
from copy import deepcopy
from dataclasses import FrozenInstanceError
import hashlib
import json
import os
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest.mock import AsyncMock, patch

from atomloom import (
    AppGuardedObjectField, AppGuardedObjectOutput, AppGuardedRecordOutput,
    AsyncEngine, Engine, EngineError, app_guarded_object_output,
    app_guarded_record_output, _contract_report,
)

BINARY = os.getenv("ATOMLOOM_TEST_BINARY")
LO, HI = -(1 << 63), (1 << 63) - 1
PLAN, LOCK = "a" * 64, "b" * 64
META = "https://json-schema.org/draft/2020-12/schema"
INT = {"type": "integer", "minimum": LO, "maximum": HI}
ROW = {"type": "array", "maxItems": 2,
       "items": {"type": "object", "additionalProperties": False,
                 "required": ["name", "tick"], "properties": {"name": {"type": "string"}, "tick": INT}}}
OUTPUT = {"type": "object", "additionalProperties": False, "required": ["ok", "rank", "rows", "status"],
          "properties": {"ok": {"type": ["boolean", "null"]},
                         "rank": dict(INT, type=["integer", "null"]),
                         "rows": ROW, "status": {"type": "string"}}}
REPORT = {"contract_version": 1, "name": "reviewed", "routes": [{
    "method": "POST", "path": "/report", "request_encoding": "json_body",
    "response_media_type": "application/json", "plan_hash": PLAN,
    "input_schema": {"$schema": META, "type": "object", "additionalProperties": False,
                     "required": ["doc"], "properties": {"doc": {"type": "object"}}},
    "output_schema": OUTPUT,
}]}
PROJECTION = AppGuardedObjectOutput((
    AppGuardedObjectField("ok", "bool", True),
    AppGuardedObjectField("rank", "int64", True),
    AppGuardedObjectField("rows", "records", False, AppGuardedRecordOutput(2, (("name", "string"), ("tick", "int64")))),
    AppGuardedObjectField("status", "string", False),
))
POSITIVE = {"ok": None, "rank": None, "rows": [{"name": "α", "tick": LO}, {"name": "β", "tick": HI}],
            "status": "not_confirmed"}
OPTIONS = {"lock": "reviewed.lock", "lock_sha256": LOCK, "expect_plan": PLAN}
CANARY = "caller-text-never-echo"


class AppContractObjectSDKTest(unittest.TestCase):
    def test_native_schema_exact_and_projection_is_detached(self):
        e = Engine("unused")
        data = deepcopy(REPORT)
        with patch.object(e, "_call", return_value=data) as call:
            checked = e.app_contract("app.json", lock="snapshot.lock")
        self.assertEqual(checked, REPORT)
        self.assertEqual(data, REPORT)
        self.assertTrue(call.call_args.kwargs["strict_json"])
        route, = checked["routes"]
        guard = app_guarded_object_output(route)
        self.assertEqual(guard, PROJECTION)
        self.assertIsNone(app_guarded_record_output(route))
        with self.assertRaises(FrozenInstanceError):
            guard.fields[1].nullable = False
        route["output_schema"]["properties"]["rank"]["type"][0] = "number"
        self.assertEqual(guard, PROJECTION)
        bare = deepcopy(REPORT["routes"][0])
        bare["output_schema"] = {"type": "object"}
        self.assertIsNone(app_guarded_object_output(bare))
        bare["output_schema"] = ROW
        self.assertIsNone(app_guarded_object_output(bare))
        self.assertIsNotNone(app_guarded_record_output(bare))
        formula = {"contract_version": 1, "formula": "not-app", "plan_hash": PLAN,
                   "input_schema": REPORT["routes"][0]["input_schema"],
                   "output_schema": {"$schema": META, "type": "object", "additionalProperties": False,
                                     "required": ["body"], "properties": {"body": OUTPUT}}}
        with self.assertRaisesRegex(EngineError, "invalid_engine_response"):
            _contract_report(formula)

    def test_malformed_schemas_fail_without_dispatch(self):
        e = Engine("unused")
        mutations = [
            lambda out, fields: out.update(additionalProperties=True),
            lambda out, fields: out.update(required=["rank", "ok", "rows", "status"]),
            lambda out, fields: out.update(required=["ok", "rows", "status"]),
            lambda out, fields: fields["rank"].update(type=["null", "integer"]),
            lambda out, fields: fields["rank"].update(type=["integer", "null", "boolean"]),
            lambda out, fields: fields["rank"].update(maximum=HI + 1),
            lambda out, fields: fields["rank"].update(maximum=True),
            lambda out, fields: fields["rank"].update(format="int64"),
            lambda out, fields: fields["ok"].update(type=["boolean", None]),
            lambda out, fields: fields["status"].update(default=CANARY),
            lambda out, fields: fields["rows"].update(type=["array", "null"]),
            lambda out, fields: fields["rows"].update(maxItems=257),
            lambda out, fields: fields["rows"].update(maxItems=True),
            lambda out, fields: fields["rows"]["items"].update(additionalProperties=True),
            lambda out, fields: fields["rows"]["items"]["properties"]["tick"].update(type=["integer", "null"]),
            lambda out, fields: fields.update({None: {"type": "integer"}}),
            lambda out, fields: fields.update({f"extra_row_{i}": deepcopy(ROW) for i in range(4)})
                                    or out.update(required=sorted(fields)),
            lambda out, fields: fields.update({f"extra_scalar_{i}": {"type": "boolean"} for i in range(13)})
                                    or out.update(required=sorted(fields)),
            lambda out, fields: out.update(patternProperties={CANARY: {}}),
            lambda out, fields: out.update(properties={}, required=[]),
        ]
        for mutation in mutations:
            data = deepcopy(REPORT)
            route, = data["routes"]
            output = route["output_schema"]
            mutation(output, output["properties"])
            with patch.object(e, "_call", return_value=data):
                with self.assertRaisesRegex(EngineError, "^AtomLoom: invalid_engine_response$"):
                    e.app_contract("app.json")
            with patch.object(e, "_call") as never:
                with self.assertRaisesRegex(EngineError, "^AtomLoom: invalid_input$"):
                    e.app_invoke("app.json", "POST", "/report", {}, reviewed_route=route, **OPTIONS)
                never.assert_not_called()
        for mutated, expected in (
            (dict(REPORT["routes"][0], path="/second"), "conflict"),
            (dict(REPORT["routes"][0], plan_hash="c" * 64), "conflict"),
            (dict(REPORT["routes"][0], method="GET", request_encoding="query"), "invalid_input"),
            (dict(REPORT["routes"][0], output_schema={"type": "object"}), "invalid_input"),
            (dict(REPORT["routes"][0], output_schema=ROW), "invalid_input"),
        ):
            with patch.object(e, "_call") as never:
                with self.assertRaisesRegex(EngineError, "^AtomLoom: " + expected + "$"):
                    e.app_invoke("app.json", "POST", "/report", {}, reviewed_route=mutated, **OPTIONS)
                never.assert_not_called()

    def test_reviewed_invoke_one_native_call_and_local_closed_body(self):
        e = Engine("unused")
        inputs = {"n": HI}
        wire = b'{"n":9223372036854775807}'
        argv = ["app-invoke", str(Path("app.json").absolute()), "POST", "/report",
                "--lock", str(Path("reviewed.lock").absolute()), "--lock-sha256", LOCK, "--expect-plan", PLAN]
        route = REPORT["routes"][0]
        altered = {**POSITIVE, "rows": []}
        with patch.object(e, "_call", return_value={"body_from_native": POSITIVE}) as native:
            # The route schema cannot attest to the output key, by design.
            self.assertEqual(e.app_invoke("app.json", "POST", "/report", inputs, reviewed_route=route, **OPTIONS),
                             {"body_from_native": POSITIVE})
            native.assert_called_once_with(argv, strict_json=True, stdin_bytes=wire)
        for wrong in (
            {"result": altered, "leak": CANARY},
            {"result": dict(POSITIVE, extra=CANARY)},
            {"result": {k: v for k, v in POSITIVE.items() if k != "rank"}},
            {"result": dict(POSITIVE, rank=False)},
            {"result": dict(POSITIVE, rank=HI + 1)},
            {"result": dict(POSITIVE, status=None)},
            {"result": dict(POSITIVE, status="\ud800")},
            {"result": dict(POSITIVE, rows=POSITIVE["rows"] + [{"name": CANARY, "tick": 0}])},
            {"result": dict(POSITIVE, rows=[*POSITIVE["rows"][:1], {"name": CANARY, "tick": True}])},
            {"result": dict(POSITIVE, rows=[{"name": CANARY, "tick": None}])},
            {"result": dict(POSITIVE, rows=[{"name": CANARY, "extra": 1}])},
            {"result": dict(POSITIVE, rows=[None])},
            {"result": dict(POSITIVE, rows=None)},
            {"result": None},
        ):
            with patch.object(e, "_call", return_value=wrong) as native:
                with self.assertRaisesRegex(EngineError, "^AtomLoom: invalid_engine_response$"):
                    e.app_invoke("app.json", "POST", "/report", inputs, reviewed_route=route, **OPTIONS)
                native.assert_called_once_with(argv, strict_json=True, stdin_bytes=wire)
        with patch.object(e, "_call", return_value={"result": {"unreviewed": "legacy"}}):
            self.assertEqual(e.app_invoke("app.json", "POST", "/report", inputs, **OPTIONS),
                             {"result": {"unreviewed": "legacy"}})

    def test_selected_body_byte_cap_and_duplicate_keys(self):
        e = Engine("unused")
        route = REPORT["routes"][0]
        settings = dict(OPTIONS, reviewed_route=route)
        sample = dict(POSITIVE, status="")
        base = len(json.dumps(sample, separators=(",", ":"), ensure_ascii=False).encode())
        repeat, tail = divmod((1 << 20) - base, 6)
        large = dict(sample, status="<" * repeat + "x" * tail)
        with patch.object(e, "_call", return_value={"result": large}):
            self.assertEqual(e.app_invoke("app.json", "POST", "/report", {}, **settings), {"result": large})
        with patch.object(e, "_call", return_value={"result": dict(large, status=large["status"] + "x")}):
            with self.assertRaisesRegex(EngineError, "^AtomLoom: invalid_engine_response$"):
                e.app_invoke("app.json", "POST", "/report", {}, **settings)
        duplicate = b'{"result":{"ok":null,"rank":null,"rows":[{"name":"one","tick":1,"tick":2}],"status":"bad"}}'
        with patch("atomloom.subprocess.run", return_value=subprocess.CompletedProcess([], 0, duplicate, b"")):
            with self.assertRaisesRegex(EngineError, "^AtomLoom: invalid_engine_response$") as caught:
                e.app_invoke("app.json", "POST", "/report", {}, **settings)
            self.assertIsNone(caught.exception.__cause__)

    def test_async_route_snapshot_before_await_and_no_fallback(self):
        async def run():
            e = AsyncEngine("unused")
            route = deepcopy(REPORT["routes"][0])
            entered, release = asyncio.Event(), asyncio.Event()
            async def inside(*args, **kwargs):
                self.assertTrue(kwargs["strict_json"])
                entered.set()
                await release.wait()
                return {"result": POSITIVE}
            with patch.object(e, "_local_command", new_callable=AsyncMock, side_effect=inside) as native:
                task = asyncio.create_task(e.app_invoke("app.json", "POST", "/report", {}, reviewed_route=route, **OPTIONS))
                await entered.wait()
                route["output_schema"]["properties"]["rank"]["type"][0] = "broken after await"
                release.set()
                self.assertEqual(await task, {"result": POSITIVE})
                native.assert_awaited_once()
                with self.assertRaisesRegex(EngineError, "^AtomLoom: invalid_input$"):
                    await e.app_invoke("app.json", "POST", "/report", {}, reviewed_route=route, **OPTIONS)
                native.assert_awaited_once()
            with patch.object(e, "_local_command", new_callable=AsyncMock,
                              return_value={"result": dict(POSITIVE, rank=True)}) as native:
                with self.assertRaisesRegex(EngineError, "^AtomLoom: invalid_engine_response$"):
                    await e.app_invoke("app.json", "POST", "/report", {}, reviewed_route=REPORT["routes"][0], **OPTIONS)
                native.assert_awaited_once()
            duplicate = b'{"result":{"ok":null,"ok":false,"rank":null,"rows":[],"status":""}}'
            with patch.object(e, "_exchange", new_callable=AsyncMock, return_value=(0, duplicate, b"")):
                with self.assertRaisesRegex(EngineError, "^AtomLoom: invalid_engine_response$"):
                    await e.app_invoke("app.json", "POST", "/report", {}, reviewed_route=REPORT["routes"][0], **OPTIONS)
        asyncio.run(run())

    @unittest.skipUnless(BINARY, "actual schema-4 native binary required")
    def test_installed_native_v4_lock_and_direct_sync_async(self):
        manifest = {"schema": 4, "name": "object_native", "operations": {"fixture.echo@1.0.0": {
            "schema": 1, "name": "echo", "inputs": {"doc": "object"}, "steps": [],
            "outputs": {"result": {"ref": "inputs.doc"}},
        }}, "routes": [{"method": "POST", "format": "json", "path": "/report", "output": "result",
                        "use": "fixture.echo@1.0.0", "response_object": {"fields": {
                            "ok": {"kind": "bool", "nullable": True},
                            "rank": {"kind": "int64", "nullable": True},
                            "rows": {"kind": "records", "max_items": 2, "fields": {"name": "string", "tick": "int64"}},
                            "status": {"kind": "string", "nullable": False},
                        }}}]}
        with tempfile.TemporaryDirectory(prefix="sdk-v4-closed-object-") as tmp:
            p = Path(tmp)
            app, lock = p / "test app.json", p / "test lock.json"
            app.write_text(json.dumps(manifest), encoding="utf-8")
            cli = Path(BINARY).resolve(strict=True)
            raw_lock = subprocess.check_output([cli, "app-lock", app], timeout=10)
            lock.write_bytes(raw_lock)
            a, b = Engine(cli), AsyncEngine(cli)
            wire = json.loads(subprocess.check_output([cli, "app-contract", app, "--lock", lock], timeout=10))
            self.assertEqual(a.app_contract(app, lock=lock), wire)
            self.assertEqual(asyncio.run(b.app_contract(app, lock=lock)), wire)
            route, = wire["routes"]
            self.assertEqual(app_guarded_object_output(route), PROJECTION)
            opts = {"lock": lock, "lock_sha256": hashlib.sha256(raw_lock).hexdigest(),
                    "expect_plan": route["plan_hash"], "reviewed_route": route}
            for body in (POSITIVE, dict(POSITIVE, rank=LO), dict(POSITIVE, rank=HI)):
                self.assertEqual(a.app_invoke(app, "POST", "/report", {"doc": body}, **opts), {"result": body})
                self.assertEqual(asyncio.run(b.app_invoke(app, "POST", "/report", {"doc": body}, **opts)),
                                 {"result": body})
            for body in (dict(POSITIVE, rank=False), dict(POSITIVE, rows=[{"name": CANARY, "tick": "3"}]),
                         {k: v for k, v in POSITIVE.items() if k != "rank"}):
                with self.assertRaisesRegex(EngineError, "^AtomLoom: failed$"):
                    a.app_invoke(app, "POST", "/report", {"doc": body}, **opts)
                with self.assertRaisesRegex(EngineError, "^AtomLoom: failed$"):
                    asyncio.run(b.app_invoke(app, "POST", "/report", {"doc": body}, **opts))
            small = dict(POSITIVE, status="")
            size = len(json.dumps(small, separators=(",", ":"), ensure_ascii=False).encode())
            filled, tail = divmod((1 << 20) - size, 6)
            exact = dict(small, status="<" * filled + "x" * tail)
            self.assertEqual(a.app_invoke(app, "POST", "/report", {"doc": exact}, **opts), {"result": exact})
            self.assertEqual(asyncio.run(b.app_invoke(app, "POST", "/report", {"doc": exact}, **opts)),
                             {"result": exact})
            oversized = dict(exact, status=exact["status"] + "x")
            with self.assertRaisesRegex(EngineError, "^AtomLoom: limit$"):
                a.app_invoke(app, "POST", "/report", {"doc": oversized}, **opts)
            with self.assertRaisesRegex(EngineError, "^AtomLoom: limit$"):
                asyncio.run(b.app_invoke(app, "POST", "/report", {"doc": oversized}, **opts))
            manifest["routes"][0]["response_object"]["fields"]["rows"]["max_items"] = 1
            app.write_text(json.dumps(manifest), encoding="utf-8")
            with self.assertRaisesRegex(EngineError, "^AtomLoom: conflict$"):
                a.app_invoke(app, "POST", "/report", {"doc": POSITIVE}, **opts)
            with self.assertRaisesRegex(EngineError, "^AtomLoom: conflict$"):
                asyncio.run(b.app_invoke(app, "POST", "/report", {"doc": POSITIVE}, **opts))
            self.assertEqual(lock.read_bytes(), raw_lock)
