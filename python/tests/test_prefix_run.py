"""Checked visits to an owner-local pure-prefix run. All inputs are synthetic."""
import asyncio
import copy
import json
import os
from pathlib import Path
import sys
import tempfile
import unittest
from unittest.mock import AsyncMock, patch

from atomloom import AsyncEngine, EngineError


BINARY = os.getenv("ATOMLOOM_TEST_BINARY")
UNIX = sys.platform.startswith(("darwin", "linux", "freebsd"))
PIN = "a" * 64
DATA = {"n": (1 << 63) - 3}
FORMULA = {
    "schema": 1, "name": "prefix-visit", "inputs": {"n": "int64"},
    "steps": [{"id": key, "use": "integer.add@1.0.0",
               "with": {"left": {"ref": ref}, "right": {"value": 1}}}
              for key, ref in (("first", "inputs.n"), ("last", "steps.first"))],
    "outputs": {"result": {"ref": "steps.last"}},
}
EXPECTED = {"result": (1 << 63) - 1}


@unittest.skipUnless(UNIX, "requires a Unix prefix store")
class VisitTests(unittest.IsolatedAsyncioTestCase):
    async def test_reject_invalid_visit_before_spawning(self):
        client = AsyncEngine("unused")
        with patch.object(client, "_exchange", new=AsyncMock()) as child:
            for change in ({"inputs": None}, {"revision": 1}, {"revision": True}, {"revision": -1},
                           {"revision": 130, "inputs": None}, {"expect_plan": "F" * 64},
                           {"max_advances": 129}, {"max_advances": -1}, {"max_advances": False},
                           {"timeout": True}, {"timeout": 0}, {"timeout": float("nan")}, {"timeout": 301},
                           {"inputs": {"n": 1 << 63}}, {"inputs": {"n": 1.25}}, {"formula": []}):
                args = dict(formula=FORMULA, inputs=DATA, expect_plan=PIN, revision=0)
                with self.subTest(change=change), self.assertRaisesRegex(EngineError, "invalid_input"):
                    await client.run_prefix("unused", "fixture", **{**args, **change})
            with self.assertRaisesRegex(EngineError, "limit"):
                await client.run_prefix("unused", "fixture", FORMULA, {"n": "x" * (256 << 10)},
                                        expect_plan=PIN, revision=0)
            child.assert_not_called()

    async def test_total_deadline_includes_queue_wait_and_releases_slot(self):
        client = AsyncEngine("unused", parallelism=1, queue_timeout=10)
        await client._slots.acquire()
        try:
            with patch.object(client, "_exchange", new=AsyncMock()) as child:
                with self.assertRaisesRegex(EngineError, "deadline") as raised:
                    await client.run_prefix("unused", "fixture", FORMULA, DATA, expect_plan=PIN,
                                            revision=0, timeout=0.05)
                self.assertEqual(raised.exception.code, "deadline")
                child.assert_not_awaited()
        finally:
            client._slots.release()
        await asyncio.wait_for(client._slots.acquire(), timeout=1)
        client._slots.release()

    async def test_last_revision_is_read_only_and_rechecks_the_source(self):
        client = AsyncEngine("unused")
        final = {"id": "fixture", "plan_sha256": PIN, "revision": 129, "completed": 128, "total": 128, "done": True}
        with patch.object(client, "checkpoint_status", return_value=final), \
                patch.object(client, "validate", return_value={"plan_hash": PIN}) as validate, \
                patch.object(client, "checkpoint_result", return_value=EXPECTED) as result, \
                patch.object(client, "prefix_resume") as advance, patch.object(client, "prefix_start") as start:
            got = await client.run_prefix("unused", "fixture", FORMULA, expect_plan=PIN, revision=129)
            self.assertEqual(got, {"checkpoint": final, "outputs": EXPECTED})
            validate.return_value = {"plan_hash": "b" * 64}
            with self.assertRaisesRegex(EngineError, "conflict"):
                await client.run_prefix("unused", "fixture", FORMULA, expect_plan=PIN, revision=129)
            result.assert_awaited_once()
            start.assert_not_awaited()
            advance.assert_not_awaited()


@unittest.skipUnless(BINARY and UNIX, "build the local Unix CLI and set ATOMLOOM_TEST_BINARY")
class NativeVisitTests(unittest.IsolatedAsyncioTestCase):
    async def asyncSetUp(self):
        scratch = tempfile.TemporaryDirectory()
        self.addCleanup(scratch.cleanup)
        self.store = Path(scratch.name) / "private run"
        self.client = AsyncEngine(BINARY, parallelism=1)
        self.pin = (await self.client.validate(FORMULA))["plan_hash"]

    async def test_exact_resume_after_a_pause_and_no_implicit_start(self):
        with self.assertRaisesRegex(EngineError, "source_unavailable"):
            await self.client.run_prefix(self.store, "fixture", FORMULA, expect_plan=self.pin, revision=1)
        self.assertFalse(self.store.exists())
        first = await self.client.run_prefix(self.store, "fixture", FORMULA, DATA, expect_plan=self.pin,
                                             revision=0, max_advances=1)
        self.assertEqual(set(first), {"checkpoint"})
        state = first["checkpoint"]
        self.assertEqual((state["completed"], state["revision"], state["done"]), (1, 2, False))
        resumed = AsyncEngine(BINARY)
        for pin, rev in ((self.pin, 1), ("b" * 64, 2)):
            with self.assertRaisesRegex(EngineError, "conflict"):
                await resumed.run_prefix(self.store, "fixture", FORMULA, expect_plan=pin, revision=rev)
        with self.assertRaisesRegex(EngineError, "conflict"):
            await resumed.run_prefix(self.store, "fixture", FORMULA, DATA, expect_plan=self.pin, revision=0)
        self.assertEqual(await resumed.checkpoint_status(self.store, "fixture"), state)
        done = await resumed.run_prefix(self.store, "fixture", FORMULA, expect_plan=self.pin,
                                        revision=state["revision"])
        self.assertTrue(done["checkpoint"]["done"])
        self.assertEqual(done["outputs"], EXPECTED)
        self.assertIs(type(done["outputs"]["result"]), int)

    async def test_zero_step_formula_still_needs_a_final_commit(self):
        empty = {**FORMULA, "steps": [], "outputs": {"result": {"ref": "inputs.n"}}}
        pin = (await self.client.validate(empty))["plan_hash"]
        saved = await self.client.run_prefix(self.store, "fixture", empty, DATA, expect_plan=pin,
                                              revision=0, max_advances=0)
        self.assertFalse(saved["checkpoint"]["done"])
        self.assertEqual(saved["checkpoint"]["total"], 0)
        reread = await self.client.run_prefix(self.store, "fixture", empty, expect_plan=pin,
                                               revision=1, max_advances=0)
        self.assertEqual(reread, saved)
        final = await self.client.run_prefix(self.store, "fixture", empty, expect_plan=pin, revision=1)
        self.assertEqual(final["outputs"], {"result": DATA["n"]})
        self.assertEqual(final["checkpoint"]["revision"], 2)

    async def test_cancel_after_commit_only_advances_on_explicit_recovery(self):
        committed = asyncio.Event()
        exchange = self.client._exchange
        revisions = []

        async def lose_reply(args, work, body=b""):
            reply = await exchange(args, work, body)
            if args[0] == "invoke-prefix":
                revisions.append(args[-1])
                if args[-1] == "1" and reply[0] == 0:
                    committed.set()
                    await asyncio.Future()
            return reply

        with patch.object(self.client, "_exchange", side_effect=lose_reply):
            task = asyncio.create_task(self.client.run_prefix(
                self.store, "fixture", FORMULA, DATA, expect_plan=self.pin, revision=0))
            try:
                await asyncio.wait_for(committed.wait(), timeout=5)
            finally:
                task.cancel()
                with self.assertRaises(asyncio.CancelledError):
                    await task
        self.assertEqual(revisions, ["0", "1"])
        saved = await self.client.checkpoint_status(self.store, "fixture")
        self.assertEqual(saved["revision"], 2)
        done = await AsyncEngine(BINARY).run_prefix(
            self.store, "fixture", FORMULA, expect_plan=self.pin, revision=saved["revision"])
        self.assertEqual(done["outputs"], EXPECTED)

    async def test_lost_terminal_reply_can_only_be_read_back(self):
        exchange = self.client._exchange
        operations = []
        formula = copy.deepcopy(FORMULA)

        async def truncate_final(args, work, body=b""):
            reply = await exchange(args, work, body)
            operations.append((args[0], args[-1]))
            if args[0] == "invoke-prefix":
                # A caller edit after start must not change any in-flight resume.
                formula["steps"][0]["with"]["right"]["value"] = 77
                if args[-1] == "2" and not reply[0]:
                    return 0, b"{", b""
            return reply

        with patch.object(self.client, "_exchange", side_effect=truncate_final):
            with self.assertRaisesRegex(EngineError, "invalid_engine_response"):
                await self.client.run_prefix(self.store, "fixture", formula, DATA, expect_plan=self.pin, revision=0)
            self.assertEqual(operations, [("invoke-prefix", str(i)) for i in (0, 1, 2)])
            saved = await self.client.checkpoint_status(self.store, "fixture")
            self.assertTrue(saved["done"])
            with self.assertRaisesRegex(EngineError, "conflict"):
                await self.client.run_prefix(self.store, "fixture", formula, expect_plan=self.pin, revision=3)
            final = await self.client.run_prefix(self.store, "fixture", FORMULA, expect_plan=self.pin, revision=3)
        self.assertEqual(final, {"checkpoint": saved, "outputs": EXPECTED})
        self.assertNotIn("invoke-prefix", [cmd for cmd, _ in operations[3:]])

    async def test_invalid_progress_cannot_trigger_another_resume(self):
        exchange = self.client._exchange
        revisions = []

        async def change_total(args, work, body=b""):
            code, out, err = await exchange(args, work, body)
            revisions.append(args[-1])
            if not code and args[-1] == "1":
                changed = json.loads(out)
                changed["checkpoint"]["total"] += 1
                out = json.dumps(changed).encode()
            return code, out, err

        with patch.object(self.client, "_exchange", side_effect=change_total):
            with self.assertRaisesRegex(EngineError, "invalid_engine_response"):
                await self.client.run_prefix(self.store, "fixture", FORMULA, DATA, expect_plan=self.pin, revision=0)
        self.assertEqual(revisions, ["0", "1"])

    async def test_deadline_after_start_does_not_repeat_a_committed_write(self):
        exchange = self.client._exchange
        committed = asyncio.Event()
        revisions = []

        async def delay(args, work, body=b""):
            result = await exchange(args, work, body)
            revisions.append(args[-1])
            if result[0] == 0:
                committed.set()
                await asyncio.Future()
            return result

        with patch.object(self.client, "_exchange", side_effect=delay):
            with self.assertRaisesRegex(EngineError, "deadline"):
                await self.client.run_prefix(self.store, "fixture", FORMULA, DATA, expect_plan=self.pin,
                                             revision=0, timeout=1)
        self.assertTrue(committed.is_set())
        self.assertEqual(revisions, ["0"])
        saved = await self.client.checkpoint_status(self.store, "fixture")
        self.assertEqual((saved["revision"], saved["completed"]), (1, 0))
