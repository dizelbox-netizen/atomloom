import json
import os
from pathlib import Path
import unittest
from unittest.mock import AsyncMock, patch

from atomloom import AsyncEngine, EngineError, TracedRunError

ROOT = Path(__file__).resolve().parents[2]
BINARY = os.getenv("ATOMLOOM_TEST_BINARY")
PLAN = "a" * 64
TRACE = {"scope": "top_level", "steps": [{"id": "first", "output_kind": "int64", "state": "completed"}]}
WIRE = {"protocol": 1, "request_id": "correlation", "state": "completed", "plan_hash": PLAN,
        "outputs": {"value": (1 << 63) - 1}, "trace": TRACE}
FAILURE = {"protocol": 1, "request_id": "correlation", "state": "failed",
           "error": {"code": "invalid_input", "message": "formula rejected or failed", "stage": "atom", "node": ""}}


class AsyncTraceSDKTest(unittest.IsolatedAsyncioTestCase):
    async def test_runs_once_opt_in_and_leaves_run_default(self):
        e = AsyncEngine()
        formula = {"schema": 1, "name": "stored"}
        inputs = {"value": 9223372036854775807}
        calls = []

        async def exchange(args, _cwd, body):
            request = json.loads(body)
            calls.append((args, request))
            wire = dict(WIRE, request_id=request["request_id"])
            if "trace" not in request["payload"]:
                wire.pop("trace")
            return 0, json.dumps(wire).encode(), b""

        with patch.object(e, "_exchange", side_effect=exchange):
            self.assertEqual(await e.run_traced(formula, inputs), {
                "plan_hash": PLAN, "outputs": inputs, "trace": TRACE,
            })
            self.assertEqual(len(calls), 1)
            self.assertEqual(calls[0][0], ["invoke"])
            self.assertEqual(calls[0][1]["payload"], {"formula": formula, "inputs": inputs, "trace": "top_level"})
            self.assertEqual(await e.run(formula, inputs), inputs)
            self.assertEqual(len(calls), 2)
            self.assertEqual(calls[1][1]["payload"], {"formula": formula, "inputs": inputs})

    async def test_failed_trace_distinguishes_absence_empty_and_prefix(self):
        e = AsyncEngine()
        for failure, want in (
            (FAILURE, None),
            (dict(FAILURE, trace={"scope": "top_level", "steps": []}), {"scope": "top_level", "steps": []}),
            (dict(FAILURE, trace=TRACE), TRACE),
        ):
            invoke = AsyncMock(return_value=("correlation", json.dumps(failure).encode()))
            with patch.object(e, "_invoke", invoke):
                with self.assertRaises(TracedRunError) as caught:
                    await e.run_traced({}, {})
                invoke.assert_awaited_once()
                self.assertEqual(caught.exception.code, "invalid_input")
                self.assertEqual(caught.exception.trace, want)

    async def test_rejects_malformed_overlong_or_leaky_responses(self):
        e = AsyncEngine()
        step = TRACE["steps"][0]
        malformed = (
            dict(WIRE, trace={"scope": "nested", "steps": []}),
            dict(WIRE, trace={"scope": "top_level", "steps": [step, step]}),
            dict(WIRE, trace={"scope": "top_level", "steps": [dict(step, id=f"id{i}") for i in range(1025)]}),
            dict(WIRE, trace={"scope": "top_level", "steps": [dict(step, id="a" * 65)]}),
            dict(WIRE, trace={"scope": "top_level", "steps": [dict(step, output_kind="unknown")]}),
            dict(WIRE, trace={"scope": "top_level", "steps": [dict(step, output_kind=[])]}),
            dict(WIRE, trace={"scope": "top_level", "steps": [dict(step, state="skipped")]}),
            dict(WIRE, trace={"scope": "top_level", "steps": [dict(step, value="private")]}),
            dict(WIRE, plan_hash="A" * 64), dict(WIRE, outputs={"value": 1 << 63}),
            dict(WIRE, trace=None), {k: v for k, v in WIRE.items() if k != "trace"},
            dict(FAILURE, trace=None), dict(FAILURE, trace=TRACE, outputs={"n": "private"}),
            dict(FAILURE, error={"code": "failed"}),
            dict(FAILURE, error={"code": "failed", "message": "secret", "stage": "atom"}),
            dict(FAILURE, error={"code": "failed", "message": "secret", "stage": "atom", "node": "x" * 129}),
        )
        for reply in malformed:
            with patch.object(e, "_invoke", AsyncMock(return_value=("correlation", json.dumps(reply).encode()))):
                with self.assertRaises(EngineError) as caught:
                    await e.run_traced({}, {})
                self.assertNotIsInstance(caught.exception, TracedRunError)
                self.assertEqual(caught.exception.code, "invalid_engine_response")
        with patch.object(e, "_invoke", AsyncMock()) as call:
            with self.assertRaisesRegex(EngineError, "invalid_input"):
                await e.run_traced({}, None)
            call.assert_not_awaited()

    @unittest.skipUnless(BINARY, "build the Go binary and set ATOMLOOM_TEST_BINARY")
    async def test_real_stock_html_trace_and_native_failure_prefix(self):
        e = AsyncEngine(BINARY)
        source = ROOT / "examples" / "listings-html-workflow"
        formula = json.loads((source / "flow.loom.json").read_bytes())
        inputs = json.loads((source / "input.json").read_bytes())
        expected = json.loads((source / "expected.json").read_bytes())
        run = await e.run_traced(formula, inputs)
        self.assertEqual(run["outputs"], expected)
        self.assertEqual(run["outputs"]["report"]["state"]["listings"][1]["price"]["minor"], (1 << 63) - 1)
        self.assertEqual(run["trace"], {"scope": "top_level", "steps": [
            {"id": "cards", "output_kind": "records", "state": "completed"},
            {"id": "rows", "output_kind": "records", "state": "completed"},
            {"id": "scan", "output_kind": "object", "state": "completed"},
            {"id": "result", "output_kind": "object", "state": "completed"},
        ]})

        formula = {"schema": 1, "name": "overflow-example", "inputs": {"value": "int64"},
                   "steps": [
                       {"id": id, "use": "integer.add@1.0.0", "with": {
                           "left": {"ref": left}, "right": {"value": right},
                       }}
                       for id, left, right in (("first", "inputs.value", 0), ("second", "steps.first", 1))
                   ], "outputs": {"value": {"ref": "steps.second"}}}
        with self.assertRaises(TracedRunError) as caught:
            await e.run_traced(formula, {"value": (1 << 63) - 1})
        self.assertEqual(caught.exception.trace, TRACE)
        with self.assertRaises(TracedRunError) as caught:
            await e.run_traced(formula, {})
        self.assertIsNone(caught.exception.trace)
        formula["steps"][0]["with"]["right"]["value"] = 1
        with self.assertRaises(TracedRunError) as caught:
            await e.run_traced(formula, {"value": (1 << 63) - 1})
        self.assertEqual(caught.exception.trace, {"scope": "top_level", "steps": []})


class FormulaInspectionTests(unittest.IsolatedAsyncioTestCase):
    async def test_inspection_checks_compiled_wiring_and_freezes_the_document(self):
        from atomloom import Engine

        client = AsyncEngine()
        formula = {"schema": 1, "name": "clean", "inputs": {"raw": "string"},
                   "steps": [{"id": "trim", "use": "text.trim@1.0.0", "with": {"text": {"ref": "inputs.raw"}}}],
                   "outputs": {"clean": {"ref": "steps.trim"}}}
        atom = {"name": "text.trim", "version": "1.0.0", "effect": "pure", "inputs": {"text": "string"},
                "output": "string"}
        node = {"id": "trim", "dependencies": None, "atom": atom, "targets": {"main": atom}}
        plan = {"hash": PLAN, "nodes": [node], "outputs": {"clean": "string"}}
        wire = {"protocol": 1, "request_id": "request", "state": "completed", "plan_hash": PLAN, "plan": plan}
        for invalid in (
            dict(wire, plan_hash="b" * 64), dict(wire, outputs={"clean": "unexpected"}),
            dict(wire, plan=dict(plan, outputs={"clean": "int64"})),
            *(dict(wire, plan=dict(plan, nodes=[bad])) for bad in [
                dict(node, dependencies=["trim"]), dict(node, id="other"),
                dict(node, atom=dict(atom, version="2.0.0")), dict(node, targets={}),
                dict(node, plans={"main": PLAN}), dict(node, atom=dict(atom, inputs={"text": "int64"})),
                dict(node, atom=dict(atom, effect="write")), dict(node, control={"op": "parallel"}),
            ]),
        ):
            with patch.object(client, "_call", AsyncMock(return_value=invalid)):
                with self.assertRaisesRegex(EngineError, "invalid_engine_response"):
                    await client.inspect_formula(formula)

        async def change_after_submit(op, payload):
            self.assertEqual(op, "explain")
            self.assertNotIn("inputs", payload)
            formula["steps"].clear()
            return wire

        with patch.object(client, "_call", side_effect=change_after_submit) as query:
            report = await client.inspect_formula(formula)
        query.assert_awaited_once()
        self.assertFalse(report["inputs_checked"])
        self.assertEqual(report["steps"][0]["inputs"]["text"], {"kind": "string", "source": "inputs.raw"})
        with patch.object(Engine, "_call") as invoke:
            with self.assertRaisesRegex(EngineError, "invalid_input"):
                Engine().inspect_formula({}, [])
            with self.assertRaisesRegex(EngineError, "invalid_input"):
                Engine().run_traced({}, {}, expect_plan="not-a-pin")
            invoke.assert_not_called()

    async def test_trace_requires_the_reviewed_response_identity(self):
        client = AsyncEngine()
        with patch.object(client, "_invoke", AsyncMock(return_value=("correlation", json.dumps(WIRE).encode()))) as call:
            with self.assertRaisesRegex(EngineError, "invalid_engine_response"):
                await client.run_traced({}, {}, expect_plan="b" * 64)
            call.assert_awaited_once_with("run", {"formula": {}, "inputs": {}, "trace": "top_level", "expect_plan": "b" * 64})

    @unittest.skipUnless(BINARY, "build the Go binary and set ATOMLOOM_TEST_BINARY")
    async def test_review_wiring_and_execute_only_the_reviewed_plan(self):
        from atomloom import Engine

        sync, client = Engine(BINARY), AsyncEngine(BINARY)
        base = ROOT / "examples" / "new-open-items"
        formula, inputs, expected = (json.loads((base / (f + ".json")).read_bytes())
                                     for f in ("flow.loom", "input", "expected"))
        report = sync.inspect_formula(formula, inputs)
        self.assertEqual(await client.inspect_formula(formula, inputs), report)
        self.assertTrue(report["inputs_checked"])
        self.assertEqual(report["plan_hash"], sync.contract(formula)["plan_hash"])
        self.assertEqual(report["inputs"], {"before": "records", "now": "records"})
        self.assertEqual([s["layer"] for s in report["steps"]], [1, 1, 2, 3])
        difference = report["steps"][2]
        self.assertEqual(difference["targets"], {"main": "records.difference_by@1.0.0"})
        self.assertEqual(difference["dependencies"], ["newOpen", "oldOpen"])
        self.assertEqual(difference["inputs"], {"rows": {"kind": "records", "source": "steps.newOpen"},
                                                 "exclude": {"kind": "records", "source": "steps.oldOpen"},
                                                 "key": {"kind": "string", "source": "literal"}})
        self.assertEqual(report["outputs"]["count"], {"kind": "int64", "source": "steps.size"})
        self.assertNotIn('"status"', json.dumps(report))
        self.assertNotIn('"closed"', json.dumps(report))
        run = await client.run_traced(formula, inputs, expect_plan=report["plan_hash"])
        self.assertEqual(run, sync.run_traced(formula, inputs, expect_plan=report["plan_hash"]))
        self.assertEqual(run["outputs"], expected)
        self.assertEqual([s["id"] for s in run["trace"]["steps"]], [s["id"] for s in report["steps"]])
        with self.assertRaisesRegex(EngineError, "invalid_input"):
            await client.inspect_formula(formula, {"before": 0, "now": []})
        formula["steps"][0]["with"]["equals"] = {"value": "closed"}
        with self.assertRaises(TracedRunError) as err:
            await client.run_traced(formula, inputs, expect_plan=report["plan_hash"])
        self.assertEqual(err.exception.code, "invalid_version")
        self.assertIsNone(err.exception.trace)
        with self.assertRaises(TracedRunError) as err:
            sync.run_traced(formula, inputs, expect_plan=report["plan_hash"])
        self.assertIsNone(err.exception.trace)

    @unittest.skipUnless(BINARY, "build the Go binary and set ATOMLOOM_TEST_BINARY")
    async def test_nested_operations_wait_edges_and_branch_alternatives(self):
        client = AsyncEngine(BINARY)
        add = {"id": "sum", "use": "integer.add@1.0.0",
               "with": {"left": {"ref": "inputs.n"}, "right": {"value": 1}}}
        sub = {"schema": 1, "name": "add", "inputs": {"n": "int64"}, "steps": [add],
               "outputs": {"value": {"ref": "steps.sum"}}}
        # Deliberately place the consumer before its explicit prerequisite in the source.
        formula = {"schema": 1, "entry": {
            "schema": 1, "name": "choose", "inputs": {"n": "int64", "product": "bool"}, "steps": [
                {"id": "choose", "use": "integer.multiply@1.0.0", "depends_on": ["prior"],
                 "control": {"op": "if", "cases": {"else": "integer.add@1.0.0"}},
                 "with": {"when": {"ref": "inputs.product"}, "left": {"ref": "inputs.n"}, "right": {"value": 2}}},
                {"id": "prior", "use": "local.increment@1.0.0", "with": {"n": {"ref": "inputs.n"}}},
            ], "outputs": {"value": {"ref": "steps.choose"}}}, "definitions": {"local.increment@1.0.0": sub}}
        data = {"n": (1 << 63) - 1, "product": False}
        report = await client.inspect_formula(formula, data)
        first, last = report["steps"]
        self.assertEqual(first["nested_plans"], {"main": (await client.contract(sub))["plan_hash"]})
        self.assertEqual(last["dependencies"], ["prior"])
        self.assertEqual(last["operator"], "if")
        self.assertEqual(last["targets"], {"main": "integer.multiply@1.0.0", "else": "integer.add@1.0.0"})
        # Inspection validated the data without executing the overflowing nested addition.
        with self.assertRaises(TracedRunError) as failed:
            await client.run_traced(formula, data, expect_plan=report["plan_hash"])
        self.assertEqual(failed.exception.trace["steps"], [])
        result = await client.run_traced(formula, dict(data, n=3), expect_plan=report["plan_hash"])
        self.assertEqual(result["outputs"], {"value": 5})
