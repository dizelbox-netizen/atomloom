"""Review-only stdin draft tests; all source bytes are synthetic."""
import asyncio
from dataclasses import FrozenInstanceError
from hashlib import sha256
import json
import os
from pathlib import Path
import subprocess
import unittest
from unittest.mock import patch

from atomloom import AsyncEngine, CachePairDraftReport, Engine, EngineError
from atomloom._cache_pair_draft import CACHE_PAIR_REPLY_LIMIT

LIMIT = 256 << 10
SOURCE = '{"synthetic":"private-marker"}\r\n'
OPT = dict(source_sha256=sha256(SOURCE.encode()).hexdigest(), plan_sha256="b"*64, first="first", second="second")
ARGS = ["draft-cache-pair","--profile","v1","--source-stdin",OPT["source_sha256"],"--plan",OPT["plan_sha256"],
        "--first","first","--second","second"]
OP = "object.get_int64@1.0.0"
FORMULA = json.dumps({"steps":[{"id":x,"use":OP,"with":{"field":{"value":"private-marker"}},
                               "control":{"op":"cache"}} for x in ("first","second")]}, separators=(",",":"))
WIRE = dict(schema=1,status="review_only",source_sha256=OPT["source_sha256"],source_plan_sha256=OPT["plan_sha256"],
            draft_plan_sha256="c"*64,draft_sha256=sha256(FORMULA.encode()).hexdigest(),operation=OP,
            first="first",second="second",formula=FORMULA)


def stdout(row=WIRE):
    return json.dumps(row,ensure_ascii=True).encode()


def inner(formula):
    return {**WIRE,"formula":formula,"draft_sha256":sha256(formula.encode()).hexdigest()}


class CachePairDraftSDK(unittest.IsolatedAsyncioTestCase):
    def check_error(self, exc, wanted):
        self.assertEqual((exc.code,exc.node,exc.stage),(wanted,"",""))
        self.assertIsNone(exc.__cause__)
        self.assertIsNone(exc.__context__)

    async def test_transports_no_temporary_directory_and_repr(self):
        sync,async_ = Engine("unused"),AsyncEngine("unused")
        proc=subprocess.CompletedProcess([],0,stdout(),b"")
        with patch("tempfile.TemporaryDirectory",side_effect=AssertionError("workspace spill")), \
                patch("subprocess.run",return_value=proc) as a, patch.object(async_,"_exchange",return_value=(0,stdout(),b"")) as b:
            first=sync.draft_cache_pair(SOURCE,**OPT)
            second=await async_.draft_cache_pair(SOURCE,**OPT)
            a.assert_called_once_with([sync.binary,*ARGS],capture_output=True,timeout=sync.timeout,check=False,input=SOURCE.encode())
            b.assert_awaited_once_with(ARGS,None,SOURCE.encode(),stdout_limit=CACHE_PAIR_REPLY_LIMIT)
        self.assertEqual(first,second)
        self.assertIsInstance(first,CachePairDraftReport)
        self.assertEqual(first.formula,FORMULA)
        self.assertNotIn("private-marker",repr(first))
        with self.assertRaises(FrozenInstanceError):
            first.first = "other"

    async def test_invalid_before_process(self):
        sync,async_ = Engine("unused"),AsyncEngine("unused")
        with patch.object(sync,"_call") as a, patch.object(async_,"_exchange") as b:
            for source,opts,code in (
                (SOURCE.rstrip(),OPT,"conflict"), (" "*(LIMIT+1),OPT,"limit"),
                ("Ж"*(LIMIT//2+1),OPT,"limit"), ("\ud800",OPT,"invalid_input"),
                (b"not text",OPT,"invalid_input"), (SOURCE,{**OPT,"second":"first"},"invalid_input"),
                (SOURCE,{**OPT,"first":"^bad"},"invalid_input"), (SOURCE,{**OPT,"plan_sha256":"A"*64},"invalid_input"),
            ):
                with self.assertRaises(EngineError) as x:
                    sync.draft_cache_pair(source,**opts)
                self.assertEqual(x.exception.code,code)
                with self.assertRaises(EngineError) as y:
                    await async_.draft_cache_pair(source,**opts)
                self.assertEqual(y.exception.code,code)
            a.assert_not_called()
            b.assert_not_called()

    async def test_strict_replies_and_sanitized_failures(self):
        sync,async_ = Engine("unused"),AsyncEngine("unused")
        bad = [
            stdout({**WIRE,"schema":True}), stdout({**WIRE,"status":"deployed"}), stdout({**WIRE,"first":"wrong"}),
            stdout({**WIRE,"source_sha256":"1"*64}),stdout({**WIRE,"source_plan_sha256":"1"*64}),
            stdout({**WIRE,"draft_plan_sha256":OPT["plan_sha256"]}),stdout({**WIRE,"draft_sha256":"1"*64}),
            stdout({**WIRE,"formula":"\ud800"}), stdout({**WIRE,"formula":" "*(LIMIT+1)}),
            stdout({**WIRE,"operation":[]}),stdout({**WIRE,"extra":"private-marker"}),
            stdout(inner(FORMULA.replace('"first"','"second"'))),
            stdout(inner(FORMULA.replace('{"op":"cache"}','{"op":"cache","hidden":true}',1))),
            stdout(inner(FORMULA.replace('"steps":','"steps":[],"steps":',1))),
            stdout()[:-1]+b',"schema":1}', b'not JSON',
        ]
        for wire in bad:
            with patch("subprocess.run",return_value=subprocess.CompletedProcess([],0,wire,b"")), \
                    patch.object(async_,"_exchange",return_value=(0,wire,b"")):
                with self.assertRaises(EngineError) as x:
                    sync.draft_cache_pair(SOURCE,**OPT)
                self.check_error(x.exception,"invalid_engine_response")
                with self.assertRaises(EngineError) as y:
                    await async_.draft_cache_pair(SOURCE,**OPT)
                self.check_error(y.exception,"invalid_engine_response")
        huge=b" "*(CACHE_PAIR_REPLY_LIMIT+1)
        with patch("subprocess.run",return_value=subprocess.CompletedProcess([],0,huge,b"")):
            with self.assertRaises(EngineError) as x:
                sync.draft_cache_pair(SOURCE,**OPT)
            self.check_error(x.exception,"output_limit")
        for code, safe in (("conflict","conflict"),("private-marker","engine_failed")):
            failure=stdout({"code":code,"stage":"private-marker","node":"private-marker"})
            with patch("subprocess.run",return_value=subprocess.CompletedProcess([],1,b"",failure)), \
                    patch.object(async_,"_exchange",return_value=(1,b"",failure)):
                with self.assertRaises(EngineError) as x:
                    sync.draft_cache_pair(SOURCE,**OPT)
                self.check_error(x.exception,safe)
                with self.assertRaises(EngineError) as y:
                    await async_.draft_cache_pair(SOURCE,**OPT)
                self.check_error(y.exception,safe)

    async def test_async_cancel_releases_slot(self):
        engine=AsyncEngine("unused",parallelism=1)
        ready=asyncio.Event()

        async def blocking(*args,**kwargs):
            ready.set()
            await asyncio.Event().wait()

        with patch.object(engine,"_exchange",side_effect=blocking):
            task=asyncio.create_task(engine.draft_cache_pair(SOURCE,**OPT))
            await ready.wait()
            task.cancel()
            with self.assertRaises(asyncio.CancelledError):
                await task
        with patch.object(engine,"_exchange",return_value=(0,stdout(),b"")):
            self.assertEqual((await engine.draft_cache_pair(SOURCE,**OPT)).first,"first")

    @unittest.skipUnless(os.getenv("ATOMLOOM_TEST_CLI") and os.getenv("ATOMLOOM_CACHE_PAIR_EXAMPLE"),
                         "explicit built CLI and fictional example required")
    async def test_native_path_stdin_sync_async_parity(self):
        cli=Path(os.environ["ATOMLOOM_TEST_CLI"]).resolve(strict=True)
        fixture=Path(os.environ["ATOMLOOM_CACHE_PAIR_EXAMPLE"]).resolve(strict=True)/"flow.loom.json"
        raw=fixture.read_bytes()
        plan="ef19a5d2a1455a5bbe10d240803b3a073af5c151c5817da496c5ba02966e6d87"
        opts=dict(source_sha256=sha256(raw).hexdigest(),plan_sha256=plan,first="accepted",second="audit")
        native=json.loads(subprocess.check_output([cli,"draft-cache-pair","--profile","v1","--source",fixture,
            opts["source_sha256"],"--plan",plan,"--first","accepted","--second","audit"],timeout=10))
        with patch("tempfile.TemporaryDirectory",side_effect=AssertionError("unexpected spill")):
            sync,async_ = Engine(cli),AsyncEngine(cli)
            a=sync.draft_cache_pair(raw.decode(),**opts)
            b=await async_.draft_cache_pair(raw.decode(),**opts)
            crlf=raw+b"\r\n"
            c=await async_.draft_cache_pair(crlf.decode(),**{**opts,"source_sha256":sha256(crlf).hexdigest()})
            with self.assertRaises(EngineError) as wrong:
                sync.draft_cache_pair(raw.decode(),**{**opts,"plan_sha256":"1"*64})
            self.check_error(wrong.exception,"conflict")
        self.assertEqual(a,b)
        self.assertEqual(vars(a),native)
        self.assertNotEqual(a.source_sha256,c.source_sha256)
        self.assertEqual((a.formula,a.draft_sha256),(c.formula,c.draft_sha256))
        self.assertEqual(fixture.read_bytes(),raw)
