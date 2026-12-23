"""Authored Loom inspection is a two-phase native compile+explain, never a run."""
import asyncio
import hashlib
import json
import os
from pathlib import Path
from unittest import TestCase, IsolatedAsyncioTestCase, skipUnless
from unittest.mock import AsyncMock, patch

from atomloom import Engine, AsyncEngine, EngineError

PIN = "a" * 64
OTHER = "b" * 64
TEXT = """loom 1;
formula exact_text;
input n: int64;
input rows: records;
let max = integer.add@1.0.0(left=$inputs.n,right=0);
let count = records.count@1.0.0(rows=$inputs.rows);
output n=$steps.max;
output count=$steps.count;
"""
BUNDLE = """loom bundle 1;
def local.count@1.0.0 {
  loom 1;
  formula child;
  input rows: records;
  let count=records.count@1.0.0(rows=$inputs.rows);
  output count=$steps.count;
}
entry {
  loom 1;
  formula parent;
  input rows: records;
  let child=local.count@1.0.0(rows=$inputs.rows);
  output child=$steps.child;
}
"""
COMPILED = {"plan_hash": PIN, "formula": {"schema": 1}, "contract": {"plan_hash": PIN}}
REPORT = {"plan_hash": PIN}
BINARY = os.environ.get("ATOMLOOM_TEST_BINARY")

class InspectTextSync(TestCase):
    def test_exact_plan_pin_and_reject_drift(self):
        engine = Engine("not-called")
        with patch.object(engine,"compile_text",return_value=COMPILED) as compile, \
             patch.object(engine,"inspect_formula",return_value=REPORT) as inspect:
            self.assertEqual(engine.inspect_text(TEXT, {"n": -(1<<63)}, expect_plan=PIN), REPORT)
            compile.assert_called_once_with(TEXT)
            inspect.assert_called_once_with(COMPILED["formula"], {"n": -(1<<63)})
            inspect.reset_mock()
            with self.assertRaisesRegex(EngineError,"invalid_version"):
                engine.inspect_text(TEXT,{},expect_plan=OTHER)
            inspect.assert_not_called()
            inspect.return_value = {"plan_hash": OTHER}
            with self.assertRaisesRegex(EngineError,"invalid_engine_response"):
                engine.inspect_text(TEXT, {})
    def test_input_errors_before_compile(self):
        engine=Engine("not-called")
        with patch.object(engine,"compile_text") as compile:
            for inputs,pin in [([],None),({}, "wrong"),({"bad":float("nan")},None),
                               ({"bad":1.25},None),({"bad":2**63},None),({"bad":"\ud800"},None)]:
                with self.assertRaisesRegex(EngineError,"invalid_input"):
                    engine.inspect_text(TEXT,inputs,expect_plan=pin)
            compile.assert_not_called()
    def test_sync_nested_snapshot_pre_compile(self):
        engine=Engine("not-called")
        inputs={"rows":[{"x":[1]}]}
        def comp(source):
            inputs["rows"][0]["x"].append(99)
            return COMPILED
        with patch.object(engine,"compile_text",side_effect=comp),patch.object(engine,"inspect_formula",return_value=REPORT) as inspect:
            engine.inspect_text(TEXT,inputs)
            inspect.assert_called_once_with(COMPILED["formula"],{"rows":[{"x":[1]}]})

class InspectTextAsync(IsolatedAsyncioTestCase):
    async def test_input_snapshot_across_await(self):
        client=AsyncEngine("not-called");inputs={"rows":[{"x":[1,-2**63]}]}
        started,release=asyncio.Event(),asyncio.Event()
        async def comp(source):
            started.set()
            await release.wait()
            return COMPILED
        with patch.object(client,"compile_text",side_effect=comp),patch.object(client,"inspect_formula",AsyncMock(return_value=REPORT)) as inspect:
            task=asyncio.create_task(client.inspect_text(TEXT,inputs))
            await started.wait()
            inputs["rows"][0]["x"].append(2**63-1)
            release.set()
            self.assertEqual(await task,REPORT)
            inspect.assert_awaited_once_with(COMPILED["formula"],{"rows":[{"x":[1,-2**63]}]})
    async def test_cancellation_and_mismatched_pins(self):
        client=AsyncEngine("not-called")
        with patch.object(client,"compile_text",AsyncMock(return_value=COMPILED)),patch.object(client,"inspect_formula",AsyncMock(return_value={"plan_hash":OTHER})) as inspect:
            with self.assertRaisesRegex(EngineError,"invalid_version"):
                await client.inspect_text(TEXT,expect_plan=OTHER)
            inspect.assert_not_awaited()
            with self.assertRaisesRegex(EngineError,"invalid_engine_response"):
                await client.inspect_text(TEXT)
        async def comp(source):
            asyncio.current_task().cancel()
            return COMPILED
        with patch.object(client,"compile_text",side_effect=comp),patch.object(client,"inspect_formula",AsyncMock()) as inspect:
            task=asyncio.create_task(client.inspect_text(TEXT))
            with self.assertRaises(asyncio.CancelledError): await task
            inspect.assert_not_awaited()
    async def test_invalid_inputs_no_native_calls(self):
        client=AsyncEngine("not-called")
        with patch.object(client,"compile_text",AsyncMock()) as compile:
            with self.assertRaisesRegex(EngineError,"invalid_input"):
                await client.inspect_text(TEXT,{"rows":[float("nan")]})
            compile.assert_not_awaited()

@skipUnless(BINARY,"provide existing native CLI via ATOMLOOM_TEST_BINARY")
class NativeInspectText(IsolatedAsyncioTestCase):
    async def test_actual_flat_bundle_wiring_and_no_run(self):
        binary=Path(BINARY).resolve()
        expected=os.environ.get("ATOMLOOM_TEST_BINARY_SHA256")
        if expected:self.assertEqual(hashlib.sha256(binary.read_bytes()).hexdigest(),expected)
        sync,client=Engine(binary),AsyncEngine(binary)
        for source,values,expected_ids in [
            (TEXT,{"n":2**63-1,"rows":[{"private_fixture":"never in report"}]},["max","count"]),
            (BUNDLE,{"rows":[{}]},["child"])
        ]:
            native=sync.compile_text(source)
            with patch.object(sync,"_pure_protocol",wraps=sync._pure_protocol) as calls:
                report=sync.inspect_text(source,values,expect_plan=native["plan_hash"])
                self.assertEqual([c.args[0] for c in calls.call_args_list],["compile_text","explain"])
            with patch.object(client,"_call",wraps=client._call) as calls:
                self.assertEqual(await client.inspect_text(source,values,expect_plan=native["plan_hash"]),report)
                self.assertEqual([c.args[0] for c in calls.call_args_list],["compile_text","explain"])
            self.assertEqual(report,sync.inspect_formula(native["formula"],values))
            self.assertEqual(report["plan_hash"],native["plan_hash"])
            self.assertEqual(set(x["id"] for x in report["steps"]),set(expected_ids))
            self.assertTrue(report["inputs_checked"]);self.assertNotIn("private_fixture",json.dumps(report))
            self.assertFalse(sync.inspect_text(source)["inputs_checked"])
            self.assertFalse((await client.inspect_text(source))["inputs_checked"])
            with self.assertRaisesRegex(EngineError,"invalid_input"):
                await client.inspect_text(source,{"rows":1})
            with self.assertRaisesRegex(EngineError,"invalid_version"):
                sync.inspect_text(source,values,expect_plan="0"*64)
        self.assertTrue(report["steps"][0]["nested_plans"])
