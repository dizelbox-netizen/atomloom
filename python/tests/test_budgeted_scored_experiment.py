"""Local SDK strict receipt tests, no real external endpoints."""
import asyncio
from copy import deepcopy
import json
import sys
from pathlib import Path
import unittest
from unittest.mock import patch, AsyncMock

from atomloom import AsyncEngine, Engine, EngineError, BudgetedExperimentCandidate

PIN = "a" * 64
CANDIDATES = [BudgetedExperimentCandidate("cheap", "cheap.json", "b"*64),
              BudgetedExperimentCandidate("slow", "slow.json", "c"*64)]
COUNTERS = {"native_calls": 0, "step_budget_used": 0, "output_byte_budget_used": 16}
SCORE = {"id": "cheap", "sha256": "b"*64, "plan_sha256": "d"*64,
         "total_score": 2, "scored": 2, "failed": 0, "counters": COUNTERS}
SELECT = {"schema": 1, "artifact_sha256": PIN, "selection": {
    "status": "selected", "cases": 2, "frontier": ["cheap"], "winner": "cheap",
    "scores": [SCORE, {**SCORE, "id": "slow", "sha256": "c"*64, "plan_sha256": "e"*64,
                        "counters": {**COUNTERS, "native_calls": 1}}]}}
VERIFY = {"status": "passed", "winner": "cheap", "plan_sha256": "d"*64,
          "scorer_plan_sha256": "e"*64, "artifact_sha256": PIN, "holdout_sha256": "f"*64,
          "cases": 2, "total_score": 2, "scored": 2, "failed": 0, "counters": COUNTERS}

def wire(x):
    return json.dumps(x).encode()

class BudgetedSDK(unittest.TestCase):
    def select(self, engine, **extra):
        return engine.select_budgeted_scored_experiment("spec.json", "validation.json", scorer="scorer.json",
             candidates=extra.get("candidates", CANDIDATES), artifact="freeze.json")
    def verify(self, engine, pin=PIN):
        return engine.verify_budgeted_scored_experiment("freeze.json", "holdout.json", expect_artifact=pin)
    def both(self, action, raw, *, code=0, stderr=b""):
        with patch("atomloom._bounded_cli.read_process", return_value=raw) as sync:
            a = action(Engine())
        with patch.object(AsyncEngine, "_exchange", new_callable=AsyncMock, return_value=(code,raw,stderr)) as async_call:
            b = asyncio.run(action(AsyncEngine()))
        self.assertEqual(a,b)
        self.assertEqual(sync.call_args.args[1],async_call.call_args.args[0])
        self.assertEqual(sync.call_args.kwargs["stdout_limit"],async_call.call_args.kwargs["stdout_limit"])
        return a,sync.call_args.args[1]

    def test_sync_async_parity(self):
        report,args=self.both(self.select,wire(SELECT))
        self.assertEqual(report.winner,"cheap")
        self.assertEqual(report.artifact_sha256,PIN)
        self.assertEqual(report.scores[0].counters.native_calls,0)
        self.assertEqual(args[0],"budgeted-scored-experiment-select")
        self.assertNotIn(str(Path("holdout.json").absolute()),args)
        report,args=self.both(self.verify,wire(VERIFY))
        self.assertEqual(report.status,"passed")
        self.assertEqual(args,["budgeted-scored-experiment-verify",str(Path("freeze.json").absolute()),PIN,str(Path("holdout.json").absolute())])

    def assert_invalid(self, fn, code="invalid_engine_response"):
        with self.assertRaises(EngineError) as caught:
            fn()
        self.assertEqual(caught.exception.code,code)

    def test_pin_and_input_validation_before_dispatch(self):
        with patch("atomloom._bounded_cli.read_process") as sync:
            self.assert_invalid(lambda:self.verify(Engine(),"bad"),"invalid_input")
            self.assert_invalid(lambda:self.select(Engine(),candidates=[CANDIDATES[0]]*2),"invalid_input")
            sync.assert_not_called()
        with patch.object(AsyncEngine,"_exchange",new_callable=AsyncMock) as call:
            self.assert_invalid(lambda:asyncio.run(self.verify(AsyncEngine(),"bad")),"invalid_input")
            call.assert_not_awaited()

    def test_strict_receipts_both_engines(self):
        bad_select=[]
        for k,v in [("cases",True),("cases",65),("frontier",["slow"]),("winner","slow")]:
            x=deepcopy(SELECT);x["selection"][k]=v;bad_select.append(wire(x))
        x=deepcopy(SELECT);x["selection"]["scores"][0]["counters"]["native_calls"]=1<<41;bad_select.append(wire(x))
        x=deepcopy(SELECT);x["selection"]["scores"][0]["sha256"]="0"*64;bad_select.append(wire(x))
        x=deepcopy(SELECT);x["selection"]["scores"][0]["failed"]=1;bad_select.append(wire(x))
        bad_select.extend([b'{"schema":1,"schema":1}', b" "*17000])
        bad_verify=[]
        for k,v in [("artifact_sha256","0"*64),("total_score",2.0),("scored",True),("cases",1),("extra","private")]:
            x=deepcopy(VERIFY);x[k]=v;bad_verify.append(wire(x))
        for action, raws in ((self.select,bad_select),(self.verify,bad_verify)):
            for raw in raws:
                with patch("atomloom._bounded_cli.read_process",return_value=raw):
                    self.assert_invalid(lambda:action(Engine()))
                with patch.object(AsyncEngine,"_exchange",new_callable=AsyncMock,return_value=(0,raw,b"")):
                    self.assert_invalid(lambda:asyncio.run(action(AsyncEngine())))
        with patch.object(AsyncEngine,"_exchange",new_callable=AsyncMock,return_value=(1,b"",b'{"code":"conflict","private":"secret"}')):
            self.assert_invalid(lambda:asyncio.run(self.verify(AsyncEngine())),"conflict")

    def test_exact_stderr_boundary_sync_async(self):
        from atomloom._bounded_cli import read_process, _MAX_STDERR
        self.assertEqual(_MAX_STDERR, 8192)
        for n, expected in [(8192, "conflict"), (8193, "output_limit")]:
            msg = b'{"code":"conflict"}'.ljust(n, b" ")
            # Actual sync subprocess transport, emitting only controlled
            # synthetic error bytes; never uses a remote service.
            source = "import sys;sys.stderr.buffer.write(" + repr(msg) + ");raise SystemExit(1)"
            self.assert_invalid(lambda:read_process(sys.executable, ["-c", source], 5, stdout_limit=16384), expected)
            for action in (self.select, self.verify):
                with patch("atomloom._bounded_cli.read_process", side_effect=EngineError(expected)):
                    self.assert_invalid(lambda:action(Engine()), expected)
                with patch.object(AsyncEngine, "_exchange", new_callable=AsyncMock, return_value=(1, b"", msg)):
                    self.assert_invalid(lambda:asyncio.run(action(AsyncEngine())), expected)
        # A success with stderr is invalid below the cap, not a native error.
        for n, expected in [(8192, "invalid_engine_response"), (8193, "output_limit")]:
            msg = b" " * n
            with patch.object(AsyncEngine, "_exchange", new_callable=AsyncMock, return_value=(0, wire(VERIFY), msg)):
                self.assert_invalid(lambda:asyncio.run(self.verify(AsyncEngine())), expected)

    def test_abstention(self):
        no=deepcopy(SELECT);del no["artifact_sha256"];del no["selection"]["winner"]
        no["selection"]["status"]="no_selection";no["selection"]["frontier"]=[]
        report,_=self.both(self.select,wire(no))
        self.assertIsNone(report.artifact_sha256);self.assertIsNone(report.winner)
