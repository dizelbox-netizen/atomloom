"""Async facade exercises same private wire/owned child with explicit cancellation."""
import asyncio
import hashlib
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest

from atomloom import AsyncPureAppSession, Engine, EngineError, PureAppMethod
from test_pure_app_session import FAKE, LOCK, MANIFEST, PLAN

sha=lambda b:hashlib.sha256(b).hexdigest()

@unittest.skipUnless(os.name=="posix","POSIX private pipes")
class AsyncPureSession(unittest.IsolatedAsyncioTestCase):
    async def asyncSetUp(self):
        self.tmp=tempfile.TemporaryDirectory();self.root=Path(self.tmp.name)
        self.manifest=self.root/"app.json";self.manifest.write_bytes(MANIFEST)
        self.lock=self.root/"lock.json";self.lock.write_text(json.dumps(LOCK)+"\n")
        self.pidfile=self.root/"pid"

    async def asyncTearDown(self):self.tmp.cleanup()

    def session(self,mode="ok",**kw):
        binary=self.root/"fake"
        prefix="import os,time\nopen("+repr(str(self.pidfile))+",'w').write(str(os.getpid()))\n"
        if mode=="startup":prefix+="time.sleep(30)\n"
        fake=FAKE
        if mode=="blocked":
            marker='reply(i,{"tools":[{"name":"calc","inputSchema":ins,"outputSchema":out}]})'
            assert marker in fake
            fake=fake.replace(marker,marker+"\n  time.sleep(30)")
        binary.write_text("#!"+sys.executable+"\nMODE="+repr(mode)+"\n"+prefix+fake)
        binary.chmod(0o700)
        return AsyncPureAppSession(binary,self.manifest,self.lock,expect_binary=sha(binary.read_bytes()),
            expect_manifest=sha(MANIFEST),expect_lock=sha(self.lock.read_bytes()),methods=[PureAppMethod("calc","/run",PLAN,"int64")],**kw)

    async def wait_pid(self):
        for _ in range(100):
            if self.pidfile.exists() and self.pidfile.read_text():
                return int(self.pidfile.read_text())
            await asyncio.sleep(.01)
        self.fail("owned child did not start")

    def reaped(self,pid):
        with self.assertRaises(ProcessLookupError):os.kill(pid,0)

    async def test_exact_no_start_before_context_and_terminal_close(self):
        s=self.session(max_calls=2)
        self.assertFalse(self.pidfile.exists())
        async with s:
            pid=await self.wait_pid()
            for n in (-(1<<63),(1<<63)-1):
                self.assertEqual(await s.call("calc",{"n":n}),{"result":n})
                self.assertEqual(int(self.pidfile.read_text()),pid)
            with self.assertRaisesRegex(EngineError,"limit"):await s.call("calc",{"n":0})
        self.reaped(pid)
        await s.aclose()
        with self.assertRaisesRegex(EngineError,"policy_denied"):
            async with s:pass

    async def test_startup_cancel_repeated_and_unrelated_child(self):
        unrelated=subprocess.Popen([sys.executable,"-c","import time;time.sleep(10)"])
        try:
            s=self.session("startup",timeout=30)
            start=asyncio.create_task(s.__aenter__());pid=await self.wait_pid()
            start.cancel();await asyncio.sleep(.03);start.cancel()
            with self.assertRaises(asyncio.CancelledError):await asyncio.wait_for(start,3)
            self.reaped(pid);self.assertIsNone(unrelated.poll())
            await s.aclose()
            with self.assertRaisesRegex(EngineError,"policy_denied"):await s.call("calc",{"n":1})
        finally:
            unrelated.terminate();await asyncio.to_thread(unrelated.wait)

    async def test_cancel_call_ticker_concurrent_rejection(self):
        s=self.session("sleep",timeout=30)
        async with s:
            pid=await self.wait_pid()
            t=asyncio.create_task(s.call("calc",{"n":1}))
            ticks=0
            for _ in range(5):
                await asyncio.sleep(.02);ticks+=1
            self.assertEqual(ticks,5);self.assertFalse(t.done())
            with self.assertRaisesRegex(EngineError,"policy_denied"):await s.call("calc",{"n":2})
            with self.assertRaisesRegex(EngineError,"policy_denied"):await s.aclose()
            t.cancel();await asyncio.sleep(.03);t.cancel()
            with self.assertRaises(asyncio.CancelledError):await asyncio.wait_for(t,3)
            self.reaped(pid)
            with self.assertRaisesRegex(EngineError,"policy_denied"):await s.call("calc",{"n":3})
        await s.aclose()

    async def test_blocked_write_cancellation_and_close_interruption(self):
        s=self.session("blocked",timeout=30)
        async with s:
            pid=await self.wait_pid()
            t=asyncio.create_task(s.call("calc",{"n":"x"*131072}))
            await asyncio.sleep(.05)
            self.assertFalse(t.done())
            t.cancel()
            with self.assertRaises(asyncio.CancelledError):await asyncio.wait_for(t,3)
            self.reaped(pid)
        s=self.session("blocked",timeout=30)
        async with s:
            pid=s._native._process.pid
            closing=asyncio.create_task(s.aclose())
            await asyncio.sleep(.05);closing.cancel();await asyncio.sleep(.03);closing.cancel()
            with self.assertRaises(asyncio.CancelledError):await asyncio.wait_for(closing,3)
            self.reaped(pid)
        await s.aclose()

    async def test_late_success_must_retire(self):
        # Force a valid result to be available on the native worker while
        # the awaiting coroutine is canceled before it consumes it.
        s=self.session()
        async with s:
            pid=await self.wait_pid()
            original=s._call_native
            import threading
            completed=threading.Event();release=threading.Event()
            def late(*args):
                val=original(*args)
                completed.set()
                release.wait(timeout=2)
                return val
            s._call_native=late
            t=asyncio.create_task(s.call("calc",{"n":5}))
            for _ in range(100):
                if completed.is_set():break
                await asyncio.sleep(.01)
            self.assertTrue(completed.is_set())
            t.cancel()
            release.set()
            with self.assertRaises(asyncio.CancelledError):await asyncio.wait_for(t,3)
            self.reaped(pid)
            with self.assertRaisesRegex(EngineError,"policy_denied"):await s.call("calc",{"n":6})

    async def test_cancel_before_pin_read_and_foreign_loop(self):
        from unittest.mock import patch
        import threading
        from atomloom import _pure_app_session as core
        s=self.session()
        original=core._read_pinned;started=threading.Event()
        def delayed(*args,**kwargs):
            started.set()
            self.assertTrue(kwargs["cancel"].wait(timeout=2))
            return original(*args,**kwargs)
        with patch.object(core,"_read_pinned",side_effect=delayed):
            opening=asyncio.create_task(s.__aenter__())
            for _ in range(100):
                if started.is_set():break
                await asyncio.sleep(.01)
            self.assertTrue(started.is_set())
            opening.cancel()
            with self.assertRaises(asyncio.CancelledError):await asyncio.wait_for(opening,3)
        self.assertFalse(self.pidfile.exists())
        await s.aclose()
        s=self.session()
        async with s:
            pid=await self.wait_pid()
            def foreign():
                async def attempt():
                    with self.assertRaisesRegex(EngineError,"policy_denied"):await s.call("calc",{"n":1})
                    with self.assertRaisesRegex(EngineError,"policy_denied"):await s.aclose()
                asyncio.run(attempt())
            await asyncio.to_thread(foreign)
            self.assertEqual(await s.call("calc",{"n":7}),{"result":7})
        self.reaped(pid)

    async def test_actual_optional(self):
        binary=os.getenv("ATOMLOOM_PURE_APP_TEST_BIN");pin=os.getenv("ATOMLOOM_PURE_APP_TEST_SHA")
        if not binary or not pin:self.skipTest("stock CLI not supplied")
        doc={"schema":1,"name":"session","operations":{},"routes":[]}
        for name in ("left","right"):
            use="local."+name+"@1.0.0"
            doc["operations"][use]={"schema":1,"name":name,"inputs":{"n":"int64"},"steps":[{"id":"value","use":"integer.add@1.0.0","with":{"left":{"ref":"inputs.n"},"right":{"value":0}}}],"outputs":{"result":{"ref":"steps.value"}}}
            doc["routes"].append({"method":"POST","path":"/"+name,"format":"json","use":use,"output":"result"})
        self.manifest.write_text(json.dumps(doc));mp=sha(self.manifest.read_bytes())
        self.lock.write_bytes(await asyncio.to_thread(Engine(binary).build_app_lock,self.manifest,expect_manifest=mp));lp=sha(self.lock.read_bytes())
        methods=[PureAppMethod(r["path"][1:],r["path"],r["plan_sha256"],"int64") for r in json.loads(self.lock.read_bytes())["routes"]]
        for roster in (methods[:1],methods):
            async with AsyncPureAppSession(binary,self.manifest,self.lock,expect_binary=pin,expect_manifest=mp,expect_lock=lp,methods=roster) as s:
                for m in roster:
                    for n in (-(1<<63),(1<<63)-1,0):
                        self.assertEqual(await s.call(m.name,{"n":n}),{"result":n})
                    with self.assertRaises(EngineError):await s.call(m.name,{"n":True})
                    self.assertEqual(await s.call(m.name,{"n":7}),{"result":7})
                pid=s._native._process.pid
            self.reaped(pid)
