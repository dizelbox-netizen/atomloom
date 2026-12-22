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

from atomloom import AsyncEngine, Engine, EngineError
from atomloom._validation_behavior import validation_behavior_report

BINARY = os.getenv("ATOMLOOM_TEST_BINARY")
PINS = ("a"*64, "b"*64, "c"*64, "d"*64)
CASES = "e"*64


def reply():
    return {"status":"validation_behavior","cases":2,"candidates":[
        {"status":"draft","plan_hash":PINS[0],"static_steps":1,"correct":1,"wrong":1,"failed":0,"class":0},
        {"status":"draft","plan_hash":PINS[1],"static_steps":1,"correct":1,"wrong":1,"failed":0,"class":0},
        {"status":"draft","plan_hash":PINS[2],"static_steps":2,"correct":1,"wrong":1,"failed":0,"class":1},
        {"status":"incomplete","plan_hash":PINS[3],"static_steps":1,"correct":0,"wrong":0,"failed":2,"first_failed_case":0},
    ], "classes":[{"members":[0,1]},{"members":[2]}],
        "witnesses":[{"left_class":0,"right_class":1,"case_index":1}]}


class ValidationBehaviorSDKTest(unittest.TestCase):
    def test_mock_strict_command_and_immutable_projection(self):
        candidates = [(f"{i}.loom", p) for i,p in enumerate(PINS)]
        e = Engine("unused")
        raw = reply()
        with patch.object(e, "_call", return_value=raw) as call:
            result = e.audit_validation_behavior("contract.json", "cases.json", candidates, expect_cases=CASES)
        args = call.call_args.args[0]
        self.assertEqual(args[0], "audit-validation-behavior")
        self.assertEqual(args[3:5], ["--expect-cases", CASES])
        self.assertEqual(args[5::3], ["--candidate"]*4)
        self.assertEqual(tuple(args[7::3]), PINS)
        self.assertEqual(call.call_args.kwargs, {"strict_json": True})
        self.assertEqual(result.classes, ((0,1),(2,)))
        self.assertEqual(result.candidates[3].first_failed_case, 0)
        with self.assertRaises(FrozenInstanceError):
            result.cases = 1
        raw["classes"][0]["members"].clear()
        self.assertEqual(result.classes, ((0,1),(2,)))
        async def inspect():
            a=AsyncEngine("unused")
            with patch.object(a, "_local_command", new_callable=AsyncMock, return_value=reply()) as c:
                actual=await a.audit_validation_behavior("contract.json", "cases.json", candidates, expect_cases=CASES)
            self.assertEqual(actual,result)
            self.assertEqual(c.await_args.kwargs,{"strict_json":True})
        asyncio.run(inspect())

    def test_refusal_of_malformed_or_overreported_wire(self):
        for edit in (
            lambda r:r.update(cases=True), lambda r:r.update(cases=25),
            lambda r:r.update(extra=[]), lambda r:r.update(status="holdout"),
            lambda r:r["candidates"][0].update(plan_hash=PINS[1]),
            lambda r:r["candidates"][0].update(wrong=2),
            lambda r:r["candidates"][1].update(correct=0,wrong=2),
            lambda r:r["candidates"][0].update(status="incomplete"),
            lambda r:r["candidates"][2].update(class_index=9),
            lambda r:r["candidates"][2].update({"class":2}),
            lambda r:r["candidates"][3].update(first_failed_case=1),
            lambda r:r["classes"][0].update(members=[False,1]),
            lambda r:r["classes"].append({"members":[3]}),
            lambda r:r["witnesses"].clear(),
            lambda r:r["witnesses"][0].update(case_index=2),
            lambda r:r["witnesses"][0].update(right_class=True),
        ):
            raw=reply()
            edit(raw)
            with self.assertRaisesRegex(EngineError,"invalid_engine_response"):
                validation_behavior_report(raw,PINS)
        # A failed candidate with no completed class is legal.
        ok=reply()
        ok["classes"]=[]; ok["witnesses"]=[]
        for r in ok["candidates"]:
            r.pop("class",None)
            r.update(status="incomplete",correct=0,wrong=0,failed=2,first_failed_case=0)
        self.assertEqual(validation_behavior_report(ok,PINS).classes,())

    def test_bad_local_options_and_redacted_errors(self):
        e=Engine("unused")
        candidates=[("one.loom",PINS[0]),("two.loom",PINS[1])]
        with patch.object(e,"_call") as call:
            for roster,pin,code in (
                (candidates,"wrong","invalid_input"),
                (candidates[:1],CASES,"invalid_input"),
                ([candidates[0],candidates[0]],CASES,"conflict"),
                (candidates*5,CASES,"limit"),
            ):
                with self.assertRaisesRegex(EngineError,code):
                    e.audit_validation_behavior("contract","cases",roster,expect_cases=pin)
            call.assert_not_called()
        with patch.object(e,"_call",side_effect=EngineError("private-code")):
            with self.assertRaisesRegex(EngineError,"invalid_engine_response") as exc:
                e.audit_validation_behavior("contract","cases",candidates,expect_cases=CASES)
            self.assertIsNone(exc.exception.__context__)
        async def check():
            a=AsyncEngine("unused")
            with patch.object(a,"_local_command",new_callable=AsyncMock,side_effect=EngineError("private-code")) as c:
                with self.assertRaisesRegex(EngineError,"invalid_engine_response") as exc:
                    await a.audit_validation_behavior("contract","cases",candidates,expect_cases=CASES)
                self.assertIsNone(exc.exception.__context__)
                with self.assertRaisesRegex(EngineError,"invalid_input"):
                    await a.audit_validation_behavior("contract","cases",candidates,expect_cases="bad")
                self.assertEqual(c.await_count,1)
        asyncio.run(check())

    def test_recursive_sync_cli_error_is_redacted(self):
        engine = Engine("unused")
        candidates = [("one.loom", PINS[0]), ("two.loom", PINS[1])]
        # The bounded mock is a local tool transport regression. Do not start
        # a child, read staged inputs, or model a browser/network interaction.
        marker = "private-shape"
        result = subprocess.CompletedProcess([], 1, b"", b'[' * 1500 + b'"private-shape"' + b']' * 1500)
        with patch("atomloom.subprocess.run", return_value=result) as invoked:
            with self.assertRaisesRegex(EngineError, "invalid_engine_response") as exc:
                engine.audit_validation_behavior("contract", "cases", candidates, expect_cases=CASES)
        self.assertEqual(invoked.call_count, 1)
        self.assertIsNone(exc.exception.__context__)
        self.assertIsNone(exc.exception.__cause__)
        self.assertNotIn(marker, str(exc.exception))

    def test_strict_stderr_shape_is_identical_for_sync_and_async(self):
        marker = "private-shape"
        cases = (
            (b'"private-shape"', "invalid_engine_response", ""),
            (b'[' * 1500 + b'"private-shape"' + b']' * 1500, "invalid_engine_response", ""),
            (b'private-shape plain process diagnostics', "engine_failed", ""),
            (b'', "engine_failed", ""),
            (b'{"code":"private-shape","stage":"read","node":"private-shape"}', "engine_failed", ""),
            (b'{"code":"conflict","stage":"private-shape","node":"private-shape"}', "conflict", ""),
            (b'{"code":"source_unavailable","stage":"read","node":"private-shape"}', "source_unavailable", "read"),
        )

        def check(exc, expected, stage):
            self.assertEqual((exc.code, exc.node, exc.stage), (expected, "", stage))
            self.assertIsNone(exc.__context__)
            self.assertIsNone(exc.__cause__)
            self.assertNotIn(marker, str(exc))

        async def verify_async():
            engine = AsyncEngine("unused")
            for stderr, expected, stage in cases:
                with patch.object(engine, "_exchange", new_callable=AsyncMock,
                                  return_value=(1, b"", stderr)) as call:
                    with self.assertRaises(EngineError) as got:
                        await engine._local_command(["synthetic"], strict_json=True)
                    check(got.exception, expected, stage)
                    self.assertEqual(call.await_count, 1)

        for stderr, expected, stage in cases:
            result = subprocess.CompletedProcess([], 1, b"", stderr)
            with patch("atomloom.subprocess.run", return_value=result) as call:
                with self.assertRaises(EngineError) as got:
                    Engine("unused")._call(["synthetic"], strict_json=True)
                check(got.exception, expected, stage)
                self.assertEqual(call.call_count, 1)
        asyncio.run(verify_async())

    @unittest.skipUnless(BINARY,"stock local CLI needed")
    def test_stock_offline_sync_async_exact_cases_and_refusal(self):
        cli=Path(BINARY).resolve()
        with tempfile.TemporaryDirectory() as wd:
            d=Path(wd)
            contract=d/"contract.json"; cases=d/"cases.json"
            contract.write_text(json.dumps({"description":"Synthetic instrument control","inputs":{"reading":"int64"},
                "outputs":{"result":"int64"},"allow":["integer.add@1.0.0","integer.multiply@1.0.0","integer.parse_decimal@1.0.0"]}))
            cases.write_text(json.dumps([{"case_id":"max","input":{"reading":9223372036854775807},"expected":{"result":9223372036854775807}},
                {"case_id":"min","input":{"reading":-9223372036854775808},"expected":{"result":-9223372036854775808}}]))
            pinned=hashlib.sha256(cases.read_bytes()).hexdigest()
            candidates=[]
            for name,op,args in (
                ("echo","add","left=$inputs.reading,right=0"),
                ("echo2","multiply","left=$inputs.reading,right=1"),
                ("zero","multiply","left=$inputs.reading,right=0"),
                ("rejects","parse_decimal",'text="missing"'),
            ):
                p=d/(name+".loom"); fixed=d/(name+".json")
                p.write_text(f"loom 1; formula {name}; input reading:int64; let score=integer.{op}@1.0.0({args}); output result=$steps.score;")
                def run(*args):return subprocess.check_output([cli,*args],timeout=10)
                fixed.write_bytes(run("compile-text",p))
                candidates.append((p,json.loads(run("explain",fixed))["hash"]))
            e=Engine(cli)
            report=e.audit_validation_behavior(contract,cases,candidates,expect_cases=pinned)
            self.assertEqual(report.classes,((0,1),(2,)))
            self.assertEqual([(x.correct,x.wrong,x.failed) for x in report.candidates],[(2,0,0),(2,0,0),(0,2,0),(0,0,2)])
            self.assertEqual(report.witnesses[0].case_index,0)
            a=AsyncEngine(cli)
            self.assertEqual(asyncio.run(a.audit_validation_behavior(contract,cases,candidates,expect_cases=pinned)),report)
            with self.assertRaisesRegex(EngineError,"conflict"):
                e.audit_validation_behavior(contract,cases,[*candidates[:-1],(candidates[-1][0],"f"*64)],expect_cases=pinned)
            cases.write_bytes(cases.read_bytes()+b" ")
            with self.assertRaisesRegex(EngineError,"conflict"):
                asyncio.run(a.audit_validation_behavior(contract,cases,candidates,expect_cases=pinned))
