import asyncio
from dataclasses import FrozenInstanceError
import hashlib
import json
import os
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest.mock import AsyncMock, patch

from atomloom import AppRequestAdmission, AsyncEngine, Engine, EngineError

BINARY = os.getenv("ATOMLOOM_TEST_BINARY")
PLAN, LOCK = "a"*64, "b"*64
PATH = "/api/guarded"
EXPECTED = {"status": "admitted", "method": "POST", "path": PATH, "plan_sha256": PLAN}
SECRET = "synthetic-private-body"


class AppRequestAdmissionTest(unittest.TestCase):
    def test_exact_request_and_redacted_type(self):
        e = Engine("unused")
        payload = {"entries": [{"n": 9223372036854775807, "tag": SECRET}]}
        with patch.object(e, "_call", return_value=EXPECTED) as call, patch.object(e, "app_invoke") as dispatch:
            got = e.app_check_request("owner.json", "POST", PATH, payload, lock="lock.json",
                                      lock_sha256=LOCK, expect_plan=PLAN,
                                      pinned_packs=(("pack.json", "c"*64),))
        dispatch.assert_not_called()
        self.assertEqual(got, AppRequestAdmission("admitted", "POST", PATH, PLAN))
        self.assertNotIn(SECRET, repr(got))
        with self.assertRaises(FrozenInstanceError):
            got.path = "/other"
        self.assertEqual(call.call_args.args[0], ["app-check-request", str(Path("owner.json").absolute()),
            "POST", PATH, "--lock", str(Path("lock.json").absolute()), "--lock-sha256", LOCK,
            "--expect-plan", PLAN, "--pinned-pack", str(Path("pack.json").absolute()), "c"*64])
        self.assertEqual(json.loads(call.call_args.kwargs["stdin_bytes"]), payload)
        self.assertTrue(call.call_args.kwargs["strict_json"])
        with patch.object(e, "_call") as no:
            for method, target, lock, plan, body in [
                ("GET", PATH, LOCK, PLAN, payload), ("POST", "/../x", LOCK, PLAN, payload),
                ("POST", PATH, LOCK.upper(), PLAN, payload), ("POST", PATH, LOCK, "stale", payload),
                ("POST", PATH, LOCK, PLAN, {"entries": [1 << 63]}),
                ("POST", PATH, LOCK, PLAN, {"entries": [True, 0.1]}),
            ]:
                with self.assertRaisesRegex(EngineError, "invalid_input") as err:
                    e.app_check_request("owner.json", method, target, body, lock="lock.json",
                                        lock_sha256=lock, expect_plan=plan)
                self.assertIsNone(err.exception.__context__)
            no.assert_not_called()

    def test_malformed_wire_and_error_metadata_do_not_escape(self):
        e = Engine("unused")
        options = dict(lock="lock.json", lock_sha256=LOCK, expect_plan=PLAN)
        for bad in (dict(EXPECTED,status="approved"),dict(EXPECTED,path="/other"),
                    dict(EXPECTED,plan_sha256="0"*64),dict(EXPECTED,method="GET"),
                    dict(EXPECTED,private=SECRET)):
            with patch.object(e, "_call", return_value=bad):
                with self.assertRaisesRegex(EngineError,"invalid_engine_response") as err:
                    e.app_check_request("owner.json","POST",PATH,{},**options)
                self.assertNotIn(SECRET,str(err.exception))
        with patch.object(e,"_call",side_effect=EngineError(SECRET,stage=SECRET,node=SECRET)):
            with self.assertRaisesRegex(EngineError,"invalid_engine_response") as err:
                e.app_check_request("owner.json","POST",PATH,{},**options)
        self.assertEqual((err.exception.stage,err.exception.node),("",""))
        self.assertIsNone(err.exception.__context__)
        self.assertIsNone(err.exception.__cause__)
        raw = subprocess.CompletedProcess([],0,
            json.dumps(EXPECTED).replace('"status":','"status":"bad","status":').encode(),b"")
        with patch("atomloom.subprocess.run",return_value=raw):
            with self.assertRaisesRegex(EngineError,"invalid_engine_response"):
                e.app_check_request("owner.json","POST",PATH,{},**options)

    def test_async_strict_and_cancellation(self):
        async def check():
            e=AsyncEngine("unused")
            options=dict(lock="lock.json",lock_sha256=LOCK,expect_plan=PLAN)
            with patch.object(e,"_local_command",new_callable=AsyncMock,return_value=EXPECTED) as call:
                self.assertEqual(await e.app_check_request("owner.json","POST",PATH,{},**options),
                                 AppRequestAdmission("admitted","POST",PATH,PLAN))
                self.assertEqual(call.await_args.args[0][0],"app-check-request")
                self.assertEqual(call.await_args.kwargs,{"body":b"{}","strict_json":True})
            with patch.object(e,"_local_command",new_callable=AsyncMock,side_effect=asyncio.CancelledError) as call:
                with self.assertRaises(asyncio.CancelledError):
                    await e.app_check_request("owner.json","POST",PATH,{},**options)
                call.assert_awaited_once()
        asyncio.run(check())

    @unittest.skipUnless(BINARY, "stock local CLI required")
    def test_stock_admits_guarded_signed_bounds_without_running(self):
        cli=Path(BINARY).resolve(strict=True)
        e=Engine(cli)
        op="local.review@1.0.0"
        with tempfile.TemporaryDirectory(prefix="sdk-locked-preflight-") as work:
            root=Path(work)
            manifest,lock=root/"app.json",root/"app.lock.json"
            formula={"schema":1,"name":"synthetic","inputs":{"entries":"records"},
                "steps":[{"id":"sum","use":"records.sum@1.0.0","with":{"rows":{"ref":"inputs.entries"},"key":{"value":"n"}}}],
                "outputs":{"result":{"ref":"steps.sum"}}}
            document={"schema":2,"name":"guarded","operations":{op:formula},"routes":[{
                "method":"POST","path":PATH,"use":op,"format":"json","output":"result",
                "request_records":{"entries":{"max_items":2,"fields":{"tag":"string","n":"int64"}}}}]}
            manifest.write_text(json.dumps(document))
            actual=subprocess.run([cli,"app-lock",manifest],capture_output=True,check=True,timeout=8)
            lock.write_bytes(actual.stdout)
            pin=hashlib.sha256(actual.stdout).hexdigest()
            plan=json.loads(actual.stdout)["routes"][0]["plan_sha256"]
            options=dict(lock=lock,lock_sha256=pin,expect_plan=plan)
            for bound,step in ((9223372036854775807,1),(-9223372036854775808,-1)):
                payload={"entries":[{"n":bound,"tag":SECRET},{"n":step,"tag":"second"}]}
                got=e.app_check_request(manifest,"POST",PATH,payload,**options)
                self.assertEqual(got,AppRequestAdmission("admitted","POST",PATH,plan))
                a=AsyncEngine(cli)
                self.assertEqual(asyncio.run(a.app_check_request(manifest,"POST",PATH,payload,**options)),got)
                with self.assertRaisesRegex(EngineError,"invalid_input"):
                    e.app_invoke(manifest,"POST",PATH,payload,**options)
                self.assertEqual(e.app_invoke(manifest,"POST",PATH,{"entries":[payload["entries"][0]]},**options),
                                 {"result":bound})
            for records,code in [([{"n":0}],"invalid_input"),
                ([{"n":0,"tag":SECRET,"extra":0}],"invalid_input"),
                ([{"n":0,"tag":SECRET}]*3,"limit")]:
                with self.assertRaisesRegex(EngineError,code) as err:
                    e.app_check_request(manifest,"POST",PATH,{"entries":records},**options)
                self.assertNotIn(SECRET,str(err.exception))
            with self.assertRaisesRegex(EngineError,"conflict"):
                e.app_check_request(manifest,"POST",PATH,{"entries":[]},**dict(options,expect_plan="0"*64))
            lock.write_bytes(actual.stdout+b"\n")
            with self.assertRaisesRegex(EngineError,"conflict"):
                e.app_check_request(manifest,"POST",PATH,{"entries":[]},**options)
