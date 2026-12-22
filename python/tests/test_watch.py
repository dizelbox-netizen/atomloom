import asyncio
import json
import os
from pathlib import Path
import sys
import tempfile
import unittest
from unittest.mock import patch

from atomloom import AsyncEngine, Engine, EngineError

BINARY = os.getenv("ATOMLOOM_TEST_BINARY")
SOURCE = """loom 1;
formula watched;
input state: object;
input config: object;
input tick: int64;
input scheduled_at: int64;
let value = object.get_int64@1.0.0(object = $inputs.config, field = "value");
output state = $inputs.state;
output result = $steps.value;
"""


class WatchSDKTest(unittest.TestCase):
    def test_rejects_boolean_period_and_inconsistent_summary(self):
        watcher = Engine("unused")
        with patch.object(watcher, "_call") as child:
            with self.assertRaises(EngineError) as invalid:
                watcher.watch_tick(".", "unused", every_seconds=True, expect_plan="a" * 64)
            self.assertEqual(invalid.exception.code, "invalid_input")
            child.assert_not_called()
        with patch.object(watcher, "_call", return_value={
            "job": "watched", "binding": "a" * 64, "next_due": 11, "last_slot": 1,
            "ticks": 1, "succeeded": 1, "failed": 1, "state": {}, "last_result": 0
        }):
            with self.assertRaises(EngineError) as bad:
                watcher.watch_status(".", "unused", every_seconds=10, expect_plan="a" * 64)
            self.assertEqual(bad.exception.code, "invalid_engine_response")

    @unittest.skipUnless(BINARY and sys.platform.startswith(("darwin", "linux", "freebsd")), "local Unix binary needed")
    def test_one_committed_slot_through_installed_sync_and_async_sdk(self):
        binary = Path(BINARY).resolve()
        engine = Engine(binary)
        with tempfile.TemporaryDirectory() as scratch:
            root = Path(scratch)
            live, store, config = root / "watch.loom", root / "state", root / "config.json"
            live.write_text(SOURCE, encoding="utf-8")
            config.write_text(json.dumps({"value": -(1 << 63)}), encoding="utf-8")
            plan = engine.compile_text(SOURCE)["plan_hash"]
            options = {"every_seconds": 86400, "config": config}
            with self.assertRaises(EngineError) as wrong:
                engine.watch_tick(store, live, expect_plan="0" * 64, **options)
            self.assertEqual(wrong.exception.code, "invalid_version")
            self.assertFalse(store.exists())
            with self.assertRaises(EngineError) as missing:
                engine.watch_status(store, live, expect_plan=plan, **options)
            self.assertEqual(missing.exception.code, "source_unavailable")
            self.assertFalse(store.exists())
            first = engine.watch_tick(store, live, expect_plan=plan, **options)
            self.assertTrue(first["ran"])
            self.assertEqual(first["record"]["last_result"], -(1 << 63))
            state = (store / "state.json").read_bytes()

            async def verify():
                sdk = AsyncEngine(binary)
                self.assertEqual(await sdk.watch_status(store, live, expect_plan=plan, **options), first["record"])
                self.assertEqual(await sdk.watch_tick(store, live, expect_plan=plan, **options),
                                 {"ran": False, "record": first["record"]})

            asyncio.run(verify())
            self.assertEqual((store / "state.json").read_bytes(), state)
