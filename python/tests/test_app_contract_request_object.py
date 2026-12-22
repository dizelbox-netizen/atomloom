"""Shared SDK decoder for the native schema-5 object request contract."""
import asyncio
from copy import deepcopy
import hashlib
import json
import os
from pathlib import Path
import subprocess
from tempfile import TemporaryDirectory
import unittest
from unittest.mock import AsyncMock, patch

from atomloom import AsyncEngine, Engine, EngineError

BINARY = os.getenv("ATOMLOOM_TEST_BINARY")
LO, HI = -(1 << 63), (1 << 63) - 1
INT = {"type": "integer", "minimum": LO, "maximum": HI}
ROW = {
    "type": "array", "maxItems": 2,
    "items": {
        "type": "object", "additionalProperties": False, "required": ["id", "tag"],
        "properties": {"id": INT, "tag": {"type": "string"}},
    },
}
OBJECT = {
    "type": "object", "additionalProperties": False, "required": ["items", "note", "warehouse"],
    "properties": {"items": ROW, "note": {"type": ["string", "null"]}, "warehouse": {"type": "string"}},
}
REPORT = {
    "contract_version": 1, "name": "warehouse-request-review",
    "routes": [{
        "method": "POST", "path": "/review", "request_encoding": "json_body",
        "response_media_type": "application/json", "plan_hash": "a" * 64,
        "input_schema": {
            "$schema": "https://json-schema.org/draft/2020-12/schema", "type": "object",
            "additionalProperties": False, "required": ["request", "rows"],
            "properties": {"request": OBJECT, "rows": ROW},
        },
        "output_schema": ROW,
    }],
}


def check_both(report):
    with patch.object(Engine, "_call", return_value=report):
        sync = Engine("unused").app_contract("app.json")
    with patch.object(AsyncEngine, "_local_command", new_callable=AsyncMock, return_value=report):
        asynchronous = asyncio.run(AsyncEngine("unused").app_contract("app.json"))
    return sync, asynchronous


class AppContractRequestObjectTest(unittest.TestCase):
    def test_coexisting_guards_and_legacy_objects(self):
        for object_shape in (OBJECT, {"type": "object"}):
            report = deepcopy(REPORT)
            report["routes"][0]["input_schema"]["properties"]["request"] = deepcopy(object_shape)
            before = deepcopy(report)
            self.assertEqual(check_both(report), (before, before))
            self.assertEqual(report, before)

    def test_closed_shape_fails_identically(self):
        for defect in (
            "second", "port", "order", "extra", "nullable", "bool-limit", "overflow-limit",
            "record-open", "get", "plain", "root-open",
        ):
            with self.subTest(defect=defect):
                report = deepcopy(REPORT)
                route = report["routes"][0]
                schema = route["input_schema"]
                obj = schema["properties"]["request"]
                if defect == "second":
                    schema["properties"]["second"] = deepcopy(obj)
                    schema["required"].append("second")
                elif defect == "port":
                    schema["properties"]["request-doc"] = schema["properties"].pop("request")
                    schema["required"][0] = "request-doc"
                elif defect == "order":
                    obj["required"].reverse()
                elif defect == "extra":
                    obj["secret-server-metadata"] = True
                elif defect == "nullable":
                    obj["properties"]["note"] = {"anyOf": [{"type": "string"}, {"type": "null"}]}
                elif defect == "bool-limit":
                    obj["properties"]["items"]["maxItems"] = True
                elif defect == "overflow-limit":
                    obj["properties"]["items"]["items"]["properties"]["id"]["maximum"] = HI + 1
                elif defect == "record-open":
                    obj["properties"]["items"]["items"]["additionalProperties"] = True
                elif defect == "get":
                    route.update(method="GET", request_encoding="query")
                elif defect == "plain":
                    route.update(response_media_type="text/plain", output_schema={"type": "string"})
                elif defect == "root-open":
                    schema["additionalProperties"] = True
                with patch.object(Engine, "_call", return_value=report):
                    with self.assertRaises(EngineError) as sync:
                        Engine("unused").app_contract("app.json")
                with patch.object(AsyncEngine, "_local_command", new_callable=AsyncMock, return_value=report):
                    with self.assertRaises(EngineError) as asynchronous:
                        asyncio.run(AsyncEngine("unused").app_contract("app.json"))
                for error in (sync.exception, asynchronous.exception):
                    self.assertEqual(error.code, "invalid_engine_response")
                    self.assertNotIn("secret-server-metadata", str(error))

    @unittest.skipUnless(BINARY, "actual schema-5 native CLI required")
    def test_native_schema_and_exact_admission(self):
        manifest = {
            "schema": 5, "name": "warehouse-request-review",
            "operations": {"local.review@1.0.0": {
                "schema": 1, "name": "warehouse_review", "inputs": {"request": "object"},
                "steps": [{"id": "items", "use": "object.get_records@1.0.0",
                           "with": {"object": {"ref": "inputs.request"}, "field": {"value": "items"}}}],
                "outputs": {"accepted_items": {"ref": "steps.items"}},
            }},
            "routes": [{
                "method": "POST", "path": "/review", "use": "local.review@1.0.0",
                "format": "json", "output": "accepted_items",
                "request_object": {"request": {"fields": {
                    "warehouse": {"kind": "string", "nullable": False},
                    "note": {"kind": "string", "nullable": True},
                    "items": {"kind": "records", "max_items": 2, "fields": {"id": "int64", "tag": "string"}},
                }}},
                "response_records": {"max_items": 2, "fields": {"id": "int64", "tag": "string"}},
            }],
        }
        with TemporaryDirectory(prefix="atomloom-schema5-sdk-") as directory:
            app, lock = Path(directory) / "app.json", Path(directory) / "lock.json"
            app.write_text(json.dumps(manifest), encoding="utf-8")
            raw_lock = subprocess.check_output([BINARY, "app-lock", app], timeout=10)
            lock.write_bytes(raw_lock)
            engine, other = Engine(BINARY), AsyncEngine(BINARY)
            report = engine.app_contract(app, lock=lock)
            self.assertEqual(asyncio.run(other.app_contract(app, lock=lock)), report)
            route = report["routes"][0]
            self.assertEqual(route["input_schema"]["properties"]["request"], OBJECT)
            self.assertEqual(route["output_schema"], ROW)
            opts = {"lock": lock, "lock_sha256": hashlib.sha256(raw_lock).hexdigest(),
                    "expect_plan": route["plan_hash"]}
            data = {"request": {"warehouse": "Склад", "note": None,
                                "items": [{"id": HI, "tag": "β"}, {"id": LO, "tag": "α"}]}}
            before = deepcopy(data)
            self.assertEqual(engine.app_check_request(app, "POST", "/review", data, **opts).status, "admitted")
            self.assertEqual(asyncio.run(other.app_check_request(app, "POST", "/review", data, **opts)).status,
                             "admitted")
            self.assertEqual(data, before)
            data["request"]["items"][0]["id"] = True
            with self.assertRaises(EngineError):
                engine.app_check_request(app, "POST", "/review", data, **opts)
