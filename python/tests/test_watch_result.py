import asyncio
from dataclasses import FrozenInstanceError
import os
from pathlib import Path
import sys
import tempfile
import unittest
from unittest.mock import AsyncMock, patch

from atomloom import AsyncEngine, Engine, EngineError, WatchResult

MAX = (1 << 63) - 1
MIN = -(1 << 63)
OPTS = dict(every_seconds=30, expect_plan="a" * 64, expect_slot=253402300799, expect_tick=MAX)
REPLY = dict(slot=OPTS["expect_slot"], tick=MAX, result=None)
BINARY = os.getenv("ATOMLOOM_TEST_BINARY")
FLOW = """loom 1;
formula watched;
input state: object;
input config: object;
input tick: int64;
input scheduled_at: int64;
let value = object.get_int64@1.0.0(object = $inputs.config, field = "value");
output state = $inputs.state;
output result = $steps.value;
"""


class WatchResultSDKTest(unittest.TestCase):
    def test_sync_contract_and_immutability(self):
        sdk = Engine("unused")
        with patch.object(sdk, "_call", return_value=REPLY) as child:
            receipt = sdk.watch_result("owned", "sample.loom", initial="i.json", config="c.json", **OPTS)
            self.assertEqual(receipt, WatchResult(OPTS["expect_slot"], MAX, None))
            ab = lambda path: str(Path(path).absolute())
            child.assert_called_once_with(
                ["watch", ab("sample.loom"), "--result", "--state-dir", ab("owned"), "--every", "30s",
                 "--expect-plan", "a" * 64, "--initial", ab("i.json"), "--config", ab("c.json"),
                 "--expect-slot", "253402300799", "--expect-tick", str(MAX)], strict_json=True)
        nested = {"private-synthetic": [MIN, MAX, None, True, {}]}
        with patch.object(sdk, "_call", return_value=dict(REPLY, result=nested)):
            got = sdk.watch_result("owned", "sample.loom", **OPTS)
            nested["private-synthetic"][0] = 0
            self.assertEqual(got.result["private-synthetic"][:4], (MIN, MAX, None, True))
            self.assertNotIn("private-synthetic", repr(got))
            with self.assertRaises(FrozenInstanceError):
                got.slot = 0
            with self.assertRaises(TypeError):
                got.result["private-synthetic"] = []
            with self.assertRaises(TypeError):
                got.result["private-synthetic"][4]["x"] = 1

    def test_refuse_before_dispatch_or_without_a_matching_closed_receipt(self):
        sdk = Engine("unused")
        for bad in ({"expect_slot": True}, {"expect_slot": -1}, {"expect_slot": 253402300800},
                    {"expect_tick": False}, {"expect_tick": 0}, {"expect_tick": MAX + 1},
                    {"expect_plan": "A" * 64}, {"initial": "\0"}):
            with self.subTest(bad=bad), patch.object(sdk, "_call") as child:
                with self.assertRaises(EngineError) as exc:
                    sdk.watch_result("owned", "sample.loom", **dict(OPTS, **bad))
                self.assertEqual(exc.exception.code, "invalid_input")
                self.assertIsNone(exc.exception.__context__)
                child.assert_not_called()
        missing = dict(REPLY)
        del missing["result"]
        for reply in (missing, dict(REPLY, state={}), dict(REPLY, slot=0), dict(REPLY, tick=1),
                      dict(REPLY, tick=True), dict(REPLY, result=MAX + 1), dict(REPLY, result=1.0),
                      dict(REPLY, result="x" * (128 << 10))):
            with patch.object(sdk, "_call", return_value=reply):
                with self.assertRaises(EngineError) as exc:
                    sdk.watch_result("owned", "sample.loom", **OPTS)
                self.assertEqual(exc.exception.code, "invalid_engine_response")

    def test_child_diagnostics_redacted_both_transports(self):
        sync, asynchronous = Engine("unused"), AsyncEngine("unused")

        async def check():
            for source, safe in (("conflict", "conflict"), ("queue_deadline", "queue_deadline"),
                                 ("sentinel", "invalid_engine_response"), (None, "invalid_engine_response")):
                err = EngineError(source, stage="sentinel", node="sentinel") if source else RecursionError("sentinel")
                with patch.object(sync, "_call", side_effect=err):
                    with self.assertRaises(EngineError) as exc:
                        sync.watch_result("owned", "sample.loom", **OPTS)
                    self.assertEqual(exc.exception.code, safe)
                    self.assertNotIn("sentinel", str(exc.exception))
                    self.assertIsNone(exc.exception.__context__)
                with patch.object(asynchronous, "_local_command", new_callable=AsyncMock, side_effect=err):
                    with self.assertRaises(EngineError) as exc:
                        await asynchronous.watch_result("owned", "sample.loom", **OPTS)
                    self.assertEqual(exc.exception.code, safe)
                    self.assertNotIn("sentinel", str(exc.exception))
                    self.assertIsNone(exc.exception.__context__)
        asyncio.run(check())

    @unittest.skipUnless(BINARY and sys.platform.startswith(("darwin", "linux", "freebsd")), "local Unix CLI required")
    def test_native_current_success_is_read_only_even_under_owned_writer_lock(self):
        import fcntl
        sdk = Engine(BINARY)
        a = AsyncEngine(BINARY)
        with tempfile.TemporaryDirectory(prefix="watch-sdk-") as tmp:
            root = Path(tmp)
            flow, store, config = root / "flow.loom", root / "state", root / "config.json"
            flow.write_text(FLOW)
            config.write_text('{"value":-9223372036854775808}')
            opts = dict(every_seconds=86400, config=config, expect_plan=sdk.compile_text(FLOW)["plan_hash"])
            with self.assertRaises(EngineError) as exc:
                sdk.watch_result(store, flow, **opts, expect_slot=0, expect_tick=1)
            self.assertEqual(exc.exception.code, "source_unavailable")
            self.assertFalse(store.exists())
            advanced = sdk.watch_tick(store, flow, **opts)
            self.assertTrue(advanced["ran"])
            self.assertEqual(advanced["record"]["last_result"], MIN)
            slot = advanced["record"]["last_slot"]

            def snapshot():
                return {p.name: (p.read_bytes(), p.stat().st_mtime_ns) for p in store.iterdir()}

            before = snapshot()
            with (store / "store.lock").open("rb") as lock:
                fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
                self.assertEqual(sdk.watch_result(store, flow, **opts, expect_slot=slot, expect_tick=1),
                                 WatchResult(slot, 1, MIN))
                self.assertEqual(asyncio.run(a.watch_result(store, flow, **opts, expect_slot=slot, expect_tick=1)),
                                 WatchResult(slot, 1, MIN))
                with self.assertRaises(EngineError) as exc:
                    asyncio.run(a.watch_result(store, flow, **opts, expect_slot=slot, expect_tick=2))
                self.assertEqual(exc.exception.code, "conflict")
                with self.assertRaises(EngineError) as exc:
                    sdk.watch_result(store, flow, **dict(opts, expect_plan="0" * 64),
                                     expect_slot=slot, expect_tick=1)
                self.assertEqual(exc.exception.code, "invalid_version")
                self.assertEqual(snapshot(), before)
