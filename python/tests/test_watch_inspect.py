import asyncio
from dataclasses import FrozenInstanceError
import json
import os
from pathlib import Path
import sys
import tempfile
import unittest
from unittest.mock import AsyncMock, patch

from atomloom import AsyncEngine, Engine, EngineError, WatchScheduleProjection

from test_watch import SOURCE

BINARY = os.getenv("ATOMLOOM_TEST_BINARY")
PIN = "a" * 64
OPTIONS = dict(every_seconds=10, expect_plan=PIN, as_of_unix=205)
REPLY = {
    "ticks": 2, "succeeded": 2, "failed": 0, "last_slot": 170,
    "next_due": 180, "eligible_slot": 200, "coalesced": 2,
}


class WatchInspectSDKTest(unittest.TestCase):
    def test_strict_args_and_projection(self):
        sdk = Engine("unused")
        with patch.object(sdk, "_call", return_value=REPLY) as child:
            got = sdk.watch_inspect("store", "flow.loom", initial="in.json", config="cfg.json", **OPTIONS)
            self.assertEqual(got, WatchScheduleProjection(2, 2, 0, 170, 180, 200, 2))
            with self.assertRaises(FrozenInstanceError):
                got.ticks = 3
            ab = lambda path: str(Path(path).absolute())
            child.assert_called_once_with(
                ["watch", ab("flow.loom"), "--inspect", "--state-dir", ab("store"),
                 "--every", "10s", "--expect-plan", PIN, "--initial", ab("in.json"),
                 "--config", ab("cfg.json"), "--as-of", "205"], strict_json=True,
            )
        for changed in ({"as_of_unix": True}, {"as_of_unix": -1}, {"as_of_unix": 253402300800},
                        {"every_seconds": False}, {"expect_plan": "A" * 64}):
            with self.subTest(changed=changed), patch.object(sdk, "_call") as child:
                with self.assertRaises(EngineError) as error:
                    sdk.watch_inspect("store", "flow.loom", **dict(OPTIONS, **changed))
                self.assertEqual(error.exception.code, "invalid_input")
                child.assert_not_called()
        for changed in ({"ticks": True}, {"failed": 1}, {"next_due": 181}, {"eligible_slot": None},
                        {"eligible_slot": 190}, {"coalesced": 1}, {"result": "not metadata"},
                        {"succeeded": 1 << 63}):
            with self.subTest(changed=changed), patch.object(sdk, "_call", return_value=dict(REPLY, **changed)):
                with self.assertRaises(EngineError) as error:
                    sdk.watch_inspect("store", "flow.loom", **OPTIONS)
                self.assertEqual(error.exception.code, "invalid_engine_response")

    def test_async_strict_receipt_and_scrubbed_diagnostics(self):
        async def check():
            sdk = AsyncEngine("unused")
            with patch.object(sdk, "_local_command", new_callable=AsyncMock, return_value=REPLY) as child:
                self.assertEqual(await sdk.watch_inspect("store", "flow.loom", **OPTIONS),
                                 WatchScheduleProjection(2, 2, 0, 170, 180, 200, 2))
                self.assertEqual(child.await_args.kwargs, {"strict_json": True})
            for source, expected in (("invalid_version", "invalid_version"),
                                     ("untrusted_sentinel", "invalid_engine_response"),
                                     ("queue_deadline", "queue_deadline")):
                with patch.object(sdk, "_local_command", new_callable=AsyncMock,
                                  side_effect=EngineError(source, stage="sentinel", node="sentinel")):
                    with self.assertRaises(EngineError) as error:
                        await sdk.watch_inspect("store", "flow.loom", **OPTIONS)
                    self.assertEqual(error.exception.code, expected)
                    self.assertNotIn("sentinel", str(error.exception))
        asyncio.run(check())

    @unittest.skipUnless(BINARY and sys.platform.startswith(("darwin", "linux", "freebsd")), "local Unix binary needed")
    def test_native_metadata_while_owned_lock_is_held(self):
        import fcntl
        binary = Path(BINARY).resolve()
        sdk = Engine(binary)
        with tempfile.TemporaryDirectory() as scratch:
            root = Path(scratch)
            flow, store, config = root / "watch.loom", root / "state", root / "config.json"
            flow.write_text(SOURCE, encoding="utf-8")
            config.write_text(json.dumps({"value": -(1 << 63)}), encoding="utf-8")
            plan = sdk.compile_text(SOURCE)["plan_hash"]
            opts = dict(every_seconds=10, expect_plan=plan, config=config)
            with self.assertRaises(EngineError) as missing:
                sdk.watch_inspect(store, flow, as_of_unix=0, **opts)
            self.assertEqual(missing.exception.code, "source_unavailable")
            self.assertFalse(store.exists())
            first = sdk.watch_tick(store, flow, **opts)
            self.assertTrue(first["ran"])
            self.assertEqual(first["record"]["last_result"], -(1 << 63))
            last = first["record"]["last_slot"]
            next_due = last + 10
            data = (store / "state.json").read_bytes()
            with (store / "store.lock").open("rb+") as lock:
                fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
                with self.assertRaises(EngineError) as legacy:
                    sdk.watch_status(store, flow, **opts)
                self.assertEqual(legacy.exception.code, "conflict")
                self.assertEqual(sdk.watch_inspect(store, flow, as_of_unix=next_due - 1, **opts),
                                 WatchScheduleProjection(1, 1, 0, last, next_due, None, 0))
                self.assertEqual(sdk.watch_inspect(store, flow, as_of_unix=next_due, **opts),
                                 WatchScheduleProjection(1, 1, 0, last, next_due, next_due, 0))
                async def check():
                    client = AsyncEngine(binary)
                    got = await client.watch_inspect(store, flow, as_of_unix=next_due + 25, **opts)
                    self.assertEqual(got, WatchScheduleProjection(1, 1, 0, last, next_due, next_due + 20, 2))
                asyncio.run(check())
                self.assertEqual((store / "state.json").read_bytes(), data)
