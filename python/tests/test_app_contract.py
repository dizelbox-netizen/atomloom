import asyncio
from copy import deepcopy
import json
import os
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest.mock import patch

from atomloom import AsyncEngine, Engine, EngineError

BINARY = os.getenv("ATOMLOOM_TEST_BINARY")
ROOT = Path(__file__).resolve().parents[2] / "examples"
INT = {"type":"integer","minimum":-(1 << 63),"maximum":(1 << 63)-1}
INPUT = {"$schema":"https://json-schema.org/draft/2020-12/schema","type":"object",
         "required":["n"],"additionalProperties":False,"properties":{"n":INT}}
ROUTE = {"method":"POST","path":"/check","request_encoding":"json_body","response_media_type":"application/json",
         "plan_hash":"a"*64,"input_schema":INPUT,"output_schema":INT}
REPORT = {"contract_version":1,"name":"check","routes":[ROUTE]}
PINS = ("63bb081c796227b39fcda254a9918b53a86e1eeb3866224970a30c5eb817af7e",
        "9d88e9c3162549f85ecc313186bf43fb470e5d6ab8f1a621bb44defd232f77fd")


class AppContractSDKTest(unittest.TestCase):
    def test_schema_validation_rejects_rounded_numbers_and_private_fields(self):
        e = Engine()
        with patch.object(e, "_call", return_value=REPORT):
            self.assertEqual(e.app_contract("app.json", lock="lock.json"), REPORT)
        for change in ({"routes": [ROUTE, ROUTE]}, {"routes": [dict(ROUTE, path="//broken")]},
                       {"routes": [dict(ROUTE, formula="private")]},
                       {"routes": [dict(ROUTE, request_encoding="query")]}):
            with patch.object(e, "_call", return_value=dict(REPORT, **change)):
                with self.assertRaisesRegex(EngineError, "invalid_engine_response"):
                    e.app_contract("app.json")
        corrupt = deepcopy(REPORT)
        corrupt["routes"][0]["output_schema"]["maximum"] = float((1 << 63)-1)
        with patch.object(e, "_call", return_value=corrupt):
            with self.assertRaisesRegex(EngineError, "invalid_engine_response"):
                e.app_contract("app.json")

    @unittest.skipUnless(BINARY, "installed native CLI needed")
    def test_real_cli_locked_contract_sync_and_async(self):
        app = ROOT / "pinned-workbench" / "app.json"
        packs = [(ROOT / "pinned-map" / name, pin) for name, pin in zip(("lookup.pack.json","mapper.pack.json"), PINS)]
        args = [v for path, pin in packs for v in ("--pinned-pack", str(path), pin)]
        with tempfile.TemporaryDirectory() as tmp:
            lock = Path(tmp) / "locked app.json"
            lock.write_bytes(subprocess.check_output([BINARY, "app-lock", str(app), *args], timeout=10))
            before = lock.read_bytes()
            e = Engine(BINARY)
            report = e.app_contract(app, lock=lock, pinned_packs=packs)
            self.assertEqual(asyncio.run(AsyncEngine(BINARY).app_contract(app, lock=lock, pinned_packs=packs)), report)
            route, = report["routes"]
            self.assertEqual(route["output_schema"], {"type":"array","items":{"type":"object"}})
            self.assertEqual(route["input_schema"]["properties"], {"rows":route["output_schema"]})
            changed = Path(tmp) / "changed.json"
            changed.write_bytes(app.read_bytes() + b" ")
            with self.assertRaisesRegex(EngineError, "conflict"):
                e.app_contract(changed, lock=lock, pinned_packs=packs)
            self.assertEqual(lock.read_bytes(), before)
