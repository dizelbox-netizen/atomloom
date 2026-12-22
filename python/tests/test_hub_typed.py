import asyncio
import hashlib
import json
import os
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

from atomloom import AsyncEngine, Engine, EngineError

BINARY = os.getenv("ATOMLOOM_TEST_BINARY")


class HubTypedTest(unittest.TestCase):
    @unittest.skipUnless(BINARY, "requires local Go CLI")
    def test_clients_find_same_pinned_formulas(self):
        ops = {}
        for name, kind in (("alpha", "int64"), ("beta", "int64"), ("gamma", "string")):
            ops[f"stock.{name}@1.0.0"] = {"schema": 1, "name": name, "inputs": {"n": kind},
                                          "steps": [], "outputs": {"value": {"ref": "inputs.n"}}}
        body = json.dumps({"schema": 1, "id": "stock@1.0.0", "operations": ops}).encode()
        pin = hashlib.sha256(body).hexdigest()
        engine = Engine(BINARY)
        filters = {"inputs": {"n": "int64"}, "outputs": {"value": "int64"}, "limit": 1}
        with tempfile.TemporaryDirectory() as work:
            source = Path(work) / "stock.json"
            source.write_bytes(body)
            packs = [(source, pin)]
            first = engine.search_formulas(packs, **filters)
            self.assertEqual((first["total"], first["next"]), (2, "stock.alpha@1.0.0"))
            second = engine.search_formulas(packs, after=first["next"], **filters)
            self.assertEqual(second["operations"][0]["key"], "stock.beta@1.0.0")
            self.assertEqual(second["operations"][0]["manifest_sha256"], pin)
            self.assertIsNone(second["next"])

            async def compare():
                other = AsyncEngine(BINARY)
                self.assertEqual(await other.search_formulas(packs, **filters), first)
                self.assertEqual(await other.search_formulas(packs, after=first["next"], **filters), second)
                with self.assertRaises(EngineError) as e:
                    await other.search_formulas([(source, "0" * 64)], **filters)
                self.assertEqual(e.exception.code, "conflict")

            asyncio.run(compare())

    @unittest.skipUnless(BINARY, "requires local Go CLI")
    def test_export_keeps_the_inspected_plan_and_required_dependency(self):
        engine = Engine(BINARY)
        mapper = {"schema": 1, "name": "mapper", "inputs": {"n": "int64"},
                  "steps": [{"id": "base", "use": "stock.base.read@1.0.0", "with": {"n": {"ref": "inputs.n"}}},
                            {"id": "field", "use": "object.get_int64@1.0.0",
                             "with": {"object": {"ref": "steps.base"}, "field": {"value": "value"}}}],
                  "outputs": {"value": {"ref": "steps.field"}}}
        base = {"schema": 1, "name": "base", "inputs": {"n": "int64"}, "steps": [],
                "outputs": {"value": {"ref": "inputs.n"}}}
        with tempfile.TemporaryDirectory() as work:
            pins = []
            for name, operations in (
                ("stock.base", {"stock.base.read@1.0.0": base, "stock.base.unused@1.0.0": base}),
                ("stock.mapper", {"stock.mapper.wrap@1.0.0": mapper}),
            ):
                raw = json.dumps({"schema": 1, "id": name + "@1.0.0", "operations": operations}).encode()
                path = Path(work) / (name + ".json")
                path.write_bytes(raw)
                pins.append((path, hashlib.sha256(raw).hexdigest()))
            match, = engine.search_formulas(pins, text="mapper", outputs={"value": "int64"})["operations"]
            portable = engine.export_formula(match["key"], pins, expect_plan=match["hash"])
            self.assertEqual(set(portable["definitions"]), {"stock.base.read@1.0.0"})
            self.assertEqual(engine.contract(portable)["plan_hash"], match["hash"])
            self.assertEqual(engine.run(portable, {"n": -(1 << 63)}), {"value": -(1 << 63)})
            with self.assertRaises(EngineError) as stale:
                engine.export_formula(match["key"], pins, expect_plan="0" * 64)
            self.assertEqual(stale.exception.code, "conflict")

            async def compare():
                other = AsyncEngine(BINARY)
                self.assertEqual(await other.export_formula(match["key"], pins[::-1], expect_plan=match["hash"]), portable)
                with self.assertRaises(EngineError) as stale:
                    await other.export_formula(match["key"], pins, expect_plan="1" * 64)
                self.assertEqual(stale.exception.code, "conflict")

            asyncio.run(compare())

    def test_receipt_cannot_substitute_a_pin_or_type(self):
        engine = Engine("unused")
        plan = {"key": "stock.match@1.0.0", "pack": "stock@1.0.0", "hash": "1" * 64,
                "manifest_sha256": "2" * 64, "inputs": {"n": "int64"}, "outputs": {"v": "string"}}
        for entry in (dict(plan, manifest_sha256="0" * 64), dict(plan, outputs={"v": "int64"})):
            with patch.object(engine, "_call", return_value={"operations": [entry], "total": 1}):
                with self.assertRaises(EngineError) as e:
                    engine.search_formulas([("pack.json", "2" * 64)], outputs={"v": "string"})
                self.assertEqual(e.exception.code, "invalid_engine_response")
        with patch.object(engine, "_call") as child:
            with self.assertRaises(EngineError):
                engine.search_formulas([], outputs={"v": "string"})
            child.assert_not_called()
