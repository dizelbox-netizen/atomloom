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
    AppGuardedRecordPort,
    AppGuardedRecordOutput,
    app_guarded_record_output,
    AsyncEngine,
    Engine,
    EngineError,
    LockedAppRevision,
    _contract_report,
    app_guarded_record_ports,
)

BINARY = os.getenv("ATOMLOOM_TEST_BINARY")
INT = {"type": "integer", "minimum": -(1 << 63), "maximum": (1 << 63) - 1}
BARE = {"type":"array","items":{"type":"object"}}
ROWS = {"type":"array","maxItems":2,"items":{
    "type":"object","required":["good","n","tag"],"additionalProperties":False,
    "properties":{"good":{"type":"boolean"},"n":INT,"tag":{"type":"string"}},
}}
PORT = AppGuardedRecordPort("rows", 2, (("good", "bool"), ("n", "int64"), ("tag", "string")))
INPUT = {"$schema":"https://json-schema.org/draft/2020-12/schema","type":"object",
         "required":["rows"],"additionalProperties":False,"properties":{"rows":ROWS}}
REPORT = {"contract_version":1,"name":"reviewed","routes":[{
    "method":"POST","path":"/rows","request_encoding":"json_body","response_media_type":"application/json",
    "plan_hash":"a"*64,"input_schema":INPUT,"output_schema":BARE,
}]}


class AppContractRecordsSDKTest(unittest.TestCase):
    def test_exact_optional_projection_and_v1_formula_unchanged(self):
        e = Engine("unused")
        wire = deepcopy(REPORT)
        with patch.object(e, "_call", return_value=wire):
            report = e.app_contract("app.json", lock="reviewed.lock")
        self.assertEqual(report, REPORT)
        self.assertEqual(wire, REPORT)
        self.assertEqual(app_guarded_record_ports(report["routes"][0]), (PORT,))
        with self.assertRaises(FrozenInstanceError):
            PORT.max_items = 3
        plain = deepcopy(REPORT)
        plain["routes"][0]["input_schema"]["properties"]["rows"] = BARE
        with patch.object(e, "_call", return_value=plain):
            self.assertEqual(e.app_contract("app.json"), plain)
        self.assertEqual(app_guarded_record_ports(plain["routes"][0]), ())
        formula = {"contract_version":1,"formula":"boundary","plan_hash":"a"*64,
                   "input_schema":INPUT,"output_schema":plain["routes"][0]["input_schema"]}
        with self.assertRaisesRegex(EngineError, "invalid_engine_response"):
            _contract_report(formula)

    def test_rejects_nonprofile_input_and_output_shapes(self):
        e = Engine("unused")
        changes = [
            lambda r, p: p.update(maxItems=True),
            lambda r, p: p.update(maxItems=1025),
            lambda r, p: p.update(extra=True),
            lambda r, p: p["items"]["properties"]["n"].update(maximum=float((1 << 63)-1)),
            lambda r, p: p["items"]["properties"]["n"].update(format="int64"),
            lambda r, p: p["items"].update(required=["n","tag","good"]),
            lambda r, p: p["items"].update(additionalProperties=True),
            lambda r, p: p["items"].update(properties={"good":{"type":"object"}}),
            lambda r, p: r.update(method="GET", request_encoding="query"),
            lambda r, p: r.update(response_media_type="text/html", output_schema={"type":"string"}),
            lambda r, p: r.update(output_schema=dict(p, maxItems=True)),
        ]
        for change in changes:
            bad = deepcopy(REPORT)
            row = bad["routes"][0]
            change(row, row["input_schema"]["properties"]["rows"])
            with patch.object(e, "_call", return_value=bad):
                with self.assertRaisesRegex(EngineError, "invalid_engine_response"):
                    e.app_contract("app.json")

    def test_projection_rejects_mutated_nonwire_keys_and_preserves_legacy_names(self):
        class NoEquality:
            def __eq__(self, other):
                raise AssertionError("untyped metadata was compared")

        for change in (
            lambda schema: schema["properties"].update({1: BARE}),
            lambda schema: schema["properties"].update({None: BARE}),
            lambda schema: schema.update(required=["rows", NoEquality()]),
            lambda schema: schema["properties"]["rows"]["items"].update(required=["good", NoEquality(), "tag"]),
            lambda schema: schema["properties"].update({f"a{i}": BARE for i in range(128)}),
            lambda schema: schema.update(properties={"row-key": ROWS}, required=["row-key"]),
        ):
            route = deepcopy(REPORT["routes"][0])
            change(route["input_schema"])
            with self.assertRaisesRegex(EngineError, "invalid_engine_response"):
                app_guarded_record_ports(route)
        route = deepcopy(REPORT["routes"][0])
        route["input_schema"].update(properties={"row-key": BARE}, required=["row-key"])
        self.assertEqual(app_guarded_record_ports(route), ())

    def test_async_uses_strict_json_and_wire_preserved(self):
        async def run():
            e = AsyncEngine("unused")
            with patch.object(e, "_local_command", new_callable=AsyncMock, return_value=REPORT) as cli:
                actual = await e.app_contract("app.json", lock="reviewed.lock")
            self.assertEqual(actual, REPORT)
            self.assertEqual(cli.await_args.kwargs, {"strict_json": True})
        asyncio.run(run())

    @unittest.skipUnless(BINARY, "stock local CLI needed")
    def test_stock_v2_locked_read_and_schema_only_change(self):
        binary = Path(BINARY).resolve()
        app = {
            "schema": 2, "name": "reviewed", "operations": {"fixture.echo@1.0.0": {
                "schema": 1, "name": "echo", "inputs": {"rows":"records"}, "steps": [],
                "outputs": {"result":{"ref":"inputs.rows"}},
            }},
            "routes":[{"method":"POST","path":"/rows","use":"fixture.echo@1.0.0",
                       "format":"json","output":"result",
                       "request_records":{"rows":{"max_items":2,
                           "fields":{"good":"bool","n":"int64","tag":"string"}}}}],
        }
        altered = deepcopy(app)
        altered["routes"][0]["request_records"]["rows"]["max_items"] = 3
        with tempfile.TemporaryDirectory() as d:
            root = Path(d)
            def stage(name, content):
                src, lock = root / f"{name}.json", root / f"{name}.lock.json"
                src.write_text(json.dumps(content), encoding="utf-8")
                raw = subprocess.check_output([binary,"app-lock",src],timeout=8)
                lock.write_bytes(raw)
                return LockedAppRevision(src, lock, hashlib.sha256(raw).hexdigest())
            old, new = stage("base", app), stage("changed", altered)
            e = Engine(binary)
            wire = json.loads(subprocess.check_output([binary, "app-contract", old.manifest,
                                                       "--lock", old.lock], timeout=8))
            self.assertEqual(e.app_contract(old.manifest, lock=old.lock), wire)
            self.assertEqual(e.app_contract(old.manifest), wire)
            self.assertEqual(asyncio.run(AsyncEngine(binary).app_contract(old.manifest, lock=old.lock)), wire)
            self.assertEqual(app_guarded_record_ports(wire["routes"][0]), (PORT,))
            with self.assertRaisesRegex(EngineError,"conflict"):
                e.app_contract(new.manifest, lock=old.lock)
            comparison=e.compare_app_contracts(old,new)
            self.assertTrue(comparison["structural_changed"])
            self.assertFalse(comparison["shared_route_plan_changed"])
            self.assertEqual(comparison["routes"], [
                {"method":"POST","path":"/rows","reasons":["request_schema_changed"]},
            ])


class AppResponseRecordsSDKTest(unittest.TestCase):
    def test_sync_async_and_detached_projection(self):
        wire = deepcopy(REPORT)
        wire["routes"][0]["output_schema"] = deepcopy(ROWS)
        sync = Engine("unused")
        with patch.object(sync, "_call", return_value=wire):
            self.assertIs(sync.app_contract("app.json"), wire)
        async def inspect():
            engine = AsyncEngine("unused")
            with patch.object(engine, "_local_command", new_callable=AsyncMock, return_value=wire) as call:
                self.assertIs(await engine.app_contract("app.json"), wire)
                self.assertEqual(call.await_args.kwargs, {"strict_json": True})
        asyncio.run(inspect())
        observed = app_guarded_record_output(wire["routes"][0])
        self.assertEqual(observed, AppGuardedRecordOutput(2, PORT.fields))
        self.assertEqual(app_guarded_record_ports(wire["routes"][0]), (PORT,))
        with self.assertRaises(FrozenInstanceError):
            observed.max_items = 3
        wire["routes"][0]["output_schema"]["items"]["properties"]["tag"]["type"] = "boolean"
        self.assertEqual(observed.fields, PORT.fields)
        self.assertIsNone(app_guarded_record_output(REPORT["routes"][0]))

    def test_refuses_narrow_response_profile_errors(self):
        for update in (
            lambda r, p: p.update(maxItems=True),
            lambda r, p: p.update(maxItems=1025),
            lambda r, p: p.update(maxItems=2.0),
            lambda r, p: p.update(extra=True),
            lambda r, p: p["items"].update(required=["n","tag","good"]),
            lambda r, p: p["items"].update(additionalProperties=True),
            lambda r, p: p["items"]["properties"].update({7: INT}),
            lambda r, p: p["items"]["properties"]["n"].update(maximum=float((1 << 63)-1)),
            lambda r, p: p["items"]["properties"]["n"].update(minimum=True),
            lambda r, p: p["items"]["properties"].update(tag={"type":"array", "items":{"type":"object"}}),
            lambda r, p: r.update(method="GET", request_encoding="query"),
            lambda r, p: r.update(response_media_type="text/plain"),
        ):
            report = deepcopy(REPORT)
            route = report["routes"][0]
            route["output_schema"] = deepcopy(ROWS)
            update(route, route["output_schema"])
            with self.assertRaisesRegex(EngineError,"invalid_engine_response"):
                app_guarded_record_output(route)
            engine = Engine("unused")
            with patch.object(engine, "_call", return_value=report):
                with self.assertRaisesRegex(EngineError,"invalid_engine_response"):
                    engine.app_contract("app.json")
            async def reject():
                engine = AsyncEngine("unused")
                with patch.object(engine, "_local_command", new_callable=AsyncMock, return_value=report):
                    with self.assertRaisesRegex(EngineError,"invalid_engine_response"):
                        await engine.app_contract("app.json")
            asyncio.run(reject())

    @unittest.skipUnless(BINARY, "stock local CLI needed")
    def test_actual_locked_v3_and_legacy(self):
        binary = Path(BINARY).resolve()
        app = {
            "schema": 2, "name": "reviewed", "operations": {"fixture.echo@1.0.0": {
                "schema": 1, "name": "echo", "inputs": {"rows":"records"}, "steps": [],
                "outputs": {"result":{"ref":"inputs.rows"}},
            }},
            "routes":[{"method":"POST","path":"/rows","use":"fixture.echo@1.0.0",
                       "format":"json","output":"result",
                       "request_records":{"rows":{"max_items":2,
                           "fields":{"good":"bool","n":"int64","tag":"string"}}}}],
        }
        newer = deepcopy(app)
        newer["schema"] = 3
        newer["routes"][0]["response_records"] = {"max_items":2, "fields":{"good":"bool","n":"int64","tag":"string"}}
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            def stage(name, data):
                source, lock = root / (name + ".json"), root / (name + ".lock")
                source.write_text(json.dumps(data), encoding="utf-8")
                raw = subprocess.check_output([binary,"app-lock",source],timeout=8)
                lock.write_bytes(raw)
                return LockedAppRevision(source, lock, hashlib.sha256(raw).hexdigest())
            old, new = stage("legacy",app), stage("guarded",newer)
            engine = Engine(binary)
            base = engine.app_contract(old.manifest, lock=old.lock)
            native = json.loads(subprocess.check_output([binary,"app-contract",new.manifest,"--lock",new.lock], timeout=8))
            self.assertEqual(engine.app_contract(new.manifest,lock=new.lock),native)
            self.assertEqual(asyncio.run(AsyncEngine(binary).app_contract(new.manifest,lock=new.lock)),native)
            baseline, guarded = base["routes"][0], native["routes"][0]
            self.assertEqual(baseline["plan_hash"], guarded["plan_hash"])
            self.assertEqual(app_guarded_record_ports(guarded), (PORT,))
            self.assertIsNone(app_guarded_record_output(baseline))
            self.assertEqual(app_guarded_record_output(guarded),AppGuardedRecordOutput(2, PORT.fields))
            with self.assertRaisesRegex(EngineError,"conflict"):
                engine.app_contract(new.manifest, lock=old.lock)
            diff=engine.compare_app_contracts(old,new)
            self.assertTrue(diff["structural_changed"])
            self.assertFalse(diff["shared_route_plan_changed"])
            self.assertEqual(diff["routes"],[{"method":"POST","path":"/rows","reasons":["response_schema_changed"]}])
