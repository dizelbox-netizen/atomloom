
import asyncio
import copy
import os
import unittest

from atomloom import AsyncEngine, Engine, EngineError

BINARY = os.getenv("ATOMLOOM_TEST_BINARY")
SOURCE = """
loom bundle 1;
def local.exact@1.0.0 {
 loom 1;
 formula exact;
 input value: int64;
 let unchanged = integer.add@1.0.0(left = $inputs.value, right = 0);
 output amount = $steps.unchanged;
}
entry {
 loom 1;
 formula main;
 input value: int64;
 let result = local.exact@1.0.0(value = $inputs.value);
 let amount = object.get_int64@1.0.0(object = $steps.result, field = "amount");
 output amount = $steps.amount;
}
"""


@unittest.skipUnless(BINARY, "build the Go binary and set ATOMLOOM_TEST_BINARY")
class BundleSDKTest(unittest.TestCase):
    def test_compile_and_execute_complete_bundle(self):
        engine = Engine(BINARY)
        report = engine.compile_text(SOURCE)
        document = report["formula"]
        self.assertEqual(set(document), {"schema", "entry", "definitions"})
        self.assertEqual(set(document["definitions"]), {"local.exact@1.0.0"})
        low, high = -(2**63), 2**63 - 1
        self.assertEqual(engine.contract(document), report["contract"])
        editable = engine.render_text(document)
        self.assertEqual(editable["plan_hash"], report["plan_hash"])
        self.assertIn("def local.exact@1.0.0", editable["source"])
        self.assertEqual(engine.compile_text(editable["source"]), report)
        self.assertEqual(engine.explain(document)["hash"], report["plan_hash"])
        self.assertEqual(engine.run(document, {"value": high}), {"amount": high})
        self.assertTrue(engine.validate(document, {"value": low})["valid"])
        stats = engine.measure(document, {"value": high})
        self.assertEqual(set(stats), {"step_budget_used", "native_calls", "cache_hits", "output_byte_budget_used"})
        self.assertEqual(stats["native_calls"], 2)
        self.assertEqual(stats["step_budget_used"], 3)
        self.assertEqual(stats["cache_hits"], 0)
        self.assertGreater(stats["output_byte_budget_used"], 0)
        with self.assertRaises(EngineError) as measured_invalid:
            engine.measure(document, {"value": "private-source"})
        self.assertEqual(measured_invalid.exception.code, "invalid_input")
        self.assertNotIn("private-source", str(measured_invalid.exception))
        invalid = copy.deepcopy(document)
        invalid["definitions"] = {}
        with self.assertRaises(EngineError) as raised:
            engine.run(invalid, {"value": high})
        self.assertEqual(raised.exception.code, "invalid_version")

        async def roundtrip():
            api = AsyncEngine(BINARY)
            result = await api.compile_text(SOURCE)
            self.assertEqual(result, report)
            self.assertIn("render_text", (await api.capabilities())["operations"])
            self.assertEqual(await api.render_text(document), editable)
            self.assertEqual(await api.measure(document, {"value": high}), stats)
            self.assertEqual(await api.compile_text(editable["source"]), report)
            self.assertEqual(await api.run(result["formula"], {"value": low}), {"amount": low})
            self.assertEqual(await api.contract(result["formula"]), report["contract"])

        asyncio.run(roundtrip())


class MeasurementReportTest(unittest.TestCase):
    def test_rejects_hidden_values_and_invalid_counters(self):
        from atomloom import _measurement_report

        good = {"protocol": 1, "request_id": "test", "state": "completed", "stats": {
            "step_budget_used": 3, "native_calls": 2, "cache_hits": 0, "output_byte_budget_used": 41,
        }}
        self.assertEqual(_measurement_report(good), good["stats"])
        for bad in (dict(good, outputs={"secret": "unexpected"}),
                    dict(good, stats=dict(good["stats"], native_calls=True)),
                    dict(good, stats=dict(good["stats"], cache_hits=-1)),
                    dict(good, stats=dict(good["stats"], output_byte_budget_used=2**63)),
                    dict(good, stats=dict(good["stats"], secret=1))):
            with self.subTest(bad=bad), self.assertRaises(EngineError) as raised:
                _measurement_report(bad)
            self.assertEqual(raised.exception.code, "invalid_engine_response")
