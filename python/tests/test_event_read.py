import asyncio
import datetime
import json
import os
from pathlib import Path
import sys
import tempfile
import unittest
from unittest.mock import patch

from atomloom import AsyncEngine, Engine, EngineError

BINARY = os.getenv("ATOMLOOM_TEST_BINARY")


class EventReadTest(unittest.TestCase):
    @unittest.skipUnless(BINARY and sys.platform.startswith(("darwin", "linux", "freebsd")), "local Unix CLI required")
    def test_current_snapshot_is_read_only_and_preserves_exact_integers(self):
        demo = Path(BINARY).resolve()
        engine = Engine(demo)
        compiled = engine.local_features()
        self.assertTrue(compiled["compiled"]["local_event"])
        zone = datetime.timezone.utc

        with tempfile.TemporaryDirectory() as work:
            root = Path(work)
            store, formula, event = root / "store", root / "formula.loom", root / "event.json"
            store.mkdir(mode=0o700)
            formula.write_text("loom 1; formula local_event; input n: int64; output value = $inputs.n;")
            now = datetime.datetime.now(zone).replace(microsecond=0)
            earliest = now - datetime.timedelta(minutes=2)
            deadline = now + datetime.timedelta(minutes=5)
            cid = "read-sample"
            plan = engine.compile_text(formula.read_text(encoding="utf-8"))["plan_hash"]
            arm_options = {"source": "urn:synthetic:example", "kind": "test",
                           "not_before": earliest.isoformat(), "deadline": deadline.isoformat()}
            unopened = root / "must-not-exist"
            with self.assertRaises(EngineError) as unbound:
                engine.event_arm(unopened, cid, formula, expect_plan="0"*64, **arm_options)
            self.assertEqual(unbound.exception.code, "invalid_version")
            self.assertFalse(unopened.exists())
            armed = engine.event_arm(store, cid, formula, expect_plan=plan, **arm_options)
            self.assertEqual((armed["status"], armed["revision"]), ("waiting", 1))
            raw = lambda: {p.name: p.read_bytes() for p in store.iterdir() if p.is_file()}
            initial = raw()
            projected_time = now.isoformat().replace("+00:00", ".123456789Z")
            waiting = engine.event_status(store, cid, at=projected_time)
            self.assertEqual(waiting["event_gate"]["phase"], "waiting")
            self.assertEqual(waiting["event_gate"]["as_of"], projected_time)
            self.assertEqual(waiting["revision"], armed["revision"])
            self.assertEqual(engine.event_status(store, cid, at=deadline.isoformat())["event_gate"]["phase"], "expired")
            with self.assertRaises(EngineError) as early:
                engine.event_result(store, cid)
            self.assertEqual(early.exception.code, "conflict")
            self.assertEqual(raw(), initial)

            event.write_text(json.dumps({"specversion": "1.0", "id": "synthetic", "source": "urn:synthetic:example",
                                         "type": "test", "time": now.isoformat(), "data": {"n": -(1 << 63)}}))
            with self.assertRaises(EngineError):
                engine.event_tick(store, cid, formula, revision=waiting["revision"], expect_plan="1"*64)
            self.assertEqual(raw(), initial)
            queued = engine.event_signal(store, cid, formula, event, revision=waiting["revision"], expect_plan=plan)
            self.assertTrue(queued["accepted"])
            self.assertEqual(queued["status"], "queued")

            async def check():
                api = AsyncEngine(demo)
                self.assertEqual(await api.local_features(), compiled)
                with self.assertRaises(EngineError):
                    await api.event_tick(store, cid, formula, revision=waiting["revision"], expect_plan=plan)
                finished = await api.event_tick(store, cid, formula, revision=queued["revision"], expect_plan=plan)
                self.assertEqual(finished["status"], "succeeded")
                committed = raw()
                duplicate = await api.event_signal(store, cid, formula, event, revision=finished["revision"], expect_plan=plan)
                self.assertFalse(duplicate["accepted"])
                self.assertEqual(raw(), committed)
                matched = await api.event_status(store, cid, at=deadline.isoformat())
                self.assertEqual(matched["event_gate"]["phase"], "matched")
                self.assertEqual(matched["status"], "succeeded")
                self.assertEqual(await api.event_result(store, cid), {"value": -(1 << 63)})
                self.assertEqual(engine.event_result(store, cid), {"value": -(1 << 63)})
                self.assertEqual(raw(), committed)
            asyncio.run(check())

    def test_rejects_malformed_projection_and_bad_input(self):
        engine = Engine("unused")
        at = "2024-01-01T12:00:00.000000123+03:00"
        report = {"id":"test", "status":"waiting", "revision":1, "plan_sha256":"a"*64,
                  "event_gate":{"as_of":"2024-01-01T09:00:00.000000124Z", "not_before":"2024-01-01T00:00:00Z",
                                "deadline":"2024-01-02T00:00:00Z", "accepted":False, "phase":"waiting"}}
        with patch.object(engine, "_call", return_value=report) as child:
            with self.assertRaises(EngineError) as e:
                engine.event_status(".", "test", at=at)
            self.assertEqual(e.exception.code, "invalid_engine_response")
            child.assert_called_once()
        with patch.object(engine, "_call") as child:
            with self.assertRaises(EngineError) as e:
                engine.event_status(".", "test", at="2024-02-31T12:00:00Z")
            self.assertEqual(e.exception.code, "invalid_input")
            child.assert_not_called()


class AsyncEventRecoveryTest(unittest.IsolatedAsyncioTestCase):
    async def test_async_event_values_obey_the_same_integer_contract(self):
        client = AsyncEngine("unused")
        with patch.object(client, "_exchange", return_value=(0, b'{"n":9223372036854775808}', b"")):
            with self.assertRaisesRegex(EngineError, "invalid_engine_response"):
                await client.event_result("store", "sample")

    @unittest.skipUnless(BINARY and sys.platform.startswith(("darwin", "linux", "freebsd")), "local Unix CLI required")
    async def test_one_shot_across_clients_and_native_processes(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            store, formula, event = root / "store", root / "flow.loom", root / "event.json"
            formula.write_text("loom 1; formula gated; input n: int64; output n = $inputs.n;")
            pin = (await AsyncEngine(BINARY).compile_text(formula.read_text()))["plan_hash"]
            now = datetime.datetime.now(datetime.timezone.utc)
            payload = {"specversion": "1.0", "id": "one", "source": "urn:fixture", "type": "sample",
                       "time": now.isoformat(), "data": {"n": 42}}
            event.write_text(json.dumps(payload))
            key = (store, "recover")
            run = (*key, formula)
            armed = await AsyncEngine(BINARY).event_arm(
                *run, source=payload["source"], kind=payload["type"], expect_plan=pin,
                not_before=(now - datetime.timedelta(minutes=1)).isoformat(),
                deadline=(now + datetime.timedelta(minutes=5)).isoformat(),
            )
            self.assertEqual(armed["status"], "waiting")
            with self.assertRaisesRegex(EngineError, "conflict"):
                await AsyncEngine(BINARY).event_tick(*run, expect_plan=pin, revision=armed["revision"])
            accepted = await AsyncEngine(BINARY).event_signal(*run, event, expect_plan=pin, revision=armed["revision"])
            self.assertTrue(accepted["accepted"])
            queued = await AsyncEngine(BINARY).event_status(*key)
            self.assertEqual(queued["status"], "queued")
            with self.assertRaisesRegex(EngineError, "conflict"):
                await AsyncEngine(BINARY).event_tick(*run, expect_plan=pin, revision=armed["revision"])
            with self.assertRaisesRegex(EngineError, "invalid_version"):
                await AsyncEngine(BINARY).event_tick(*run, expect_plan="0"*64, revision=queued["revision"])
            replay = await AsyncEngine(BINARY).event_signal(*run, event, expect_plan=pin, revision=armed["revision"])
            self.assertEqual(replay, dict(queued, accepted=False))
            event.write_text(json.dumps(dict(payload, data={"n": 43})))
            with self.assertRaisesRegex(EngineError, "conflict"):
                await AsyncEngine(BINARY).event_signal(*run, event, expect_plan=pin, revision=queued["revision"])
            self.assertEqual(await AsyncEngine(BINARY).event_status(*key), queued)
            complete = await AsyncEngine(BINARY).event_tick(*run, expect_plan=pin, revision=queued["revision"])
            self.assertEqual(complete["status"], "succeeded")
            self.assertEqual(await AsyncEngine(BINARY).event_result(*key), payload["data"])

class EventCancelSDKTest(unittest.IsolatedAsyncioTestCase):
    async def test_cancel_exact_argv_closed_response_and_sanitized_timeout(self):
        sync, async_client = Engine("unused"), AsyncEngine("unused")
        pin = "a" * 64
        key = (Path("private event store"), "fixture", Path("reviewed flow.loom"))
        cancel = dict(revision=2, expect_plan=pin)
        expected = {"id": "fixture", "status": "canceled", "revision": 3, "plan_sha256": pin}
        argv = ["event-cancel", str(key[2].absolute()), "--store", str(key[0].absolute()),
                "--id", key[1], "--expect-plan", pin, "--revision", "2"]
        for client, method in ((sync, "_call"), (async_client, "_local_command")):
            async def invoke(**kwargs):
                value = client.event_cancel(*key, **kwargs)
                return await value if client is async_client else value

            with patch.object(client, method, return_value=expected) as child:
                for revision in (True, 0, (1 << 63)-1):
                    with self.assertRaisesRegex(EngineError, "invalid_input"):
                        await invoke(revision=revision, expect_plan=pin)
                child.assert_not_called()
                self.assertEqual(await invoke(**cancel), expected)
                child.assert_called_once_with(argv, strict_json=True)

            for response in ({**expected, "revision": 2}, {**expected, "status": "queued"},
                             {**expected, "plan_sha256": "b" * 64},
                             {**expected, "error": "private_marker"},
                             {**expected, "payload": {"fixture": True}}):
                with patch.object(client, method, return_value=response) as child:
                    with self.assertRaisesRegex(EngineError, "invalid_engine_response"):
                        await invoke(**cancel)
                    child.assert_called_once()

            for reported, normalized in (("deadline", "deadline"), ("forbidden_fixture_detail", "engine_failed")):
                with patch.object(client, method, side_effect=EngineError(reported, stage="private", node="private")) as child:
                    with self.assertRaises(EngineError) as caught:
                        await invoke(**cancel)
                    self.assertEqual((caught.exception.code, caught.exception.stage, caught.exception.node),
                                     (normalized, "", ""))
                    child.assert_called_once()

    async def test_caller_cancellation_never_autoretries_or_reconciles(self):
        e = AsyncEngine("unused")
        started = asyncio.Event()

        async def suspended(*args, **kwargs):
            started.set()
            await asyncio.Future()

        with patch.object(e, "_local_command", side_effect=suspended) as child:
            cancel = asyncio.create_task(e.event_cancel("store", "fixture", "flow.loom",
                                                         revision=1, expect_plan="a" * 64))
            await asyncio.wait_for(started.wait(), 2)
            cancel.cancel()
            with self.assertRaises(asyncio.CancelledError):
                await cancel
            child.assert_called_once()

    @unittest.skipUnless(BINARY and sys.platform.startswith(("darwin", "linux", "freebsd")), "local Unix CLI required")
    async def test_native_waiting_queued_and_read_only_reconciliation(self):
        sync, async_client = Engine(BINARY), AsyncEngine(BINARY)
        with tempfile.TemporaryDirectory(prefix="atomloom-event-cancel-sdk-") as temp:
            d = Path(temp)
            store, flow, event = d / "store", d / "flow.loom", d / "event.json"
            text = "loom 1; formula cancel-synthetic; input n: int64; output n = $inputs.n;"
            flow.write_text(text)
            now = datetime.datetime.now(datetime.timezone.utc)
            pin = sync.compile_text(text)["plan_hash"]
            opts = {"expect_plan": pin, "source": "urn:synthetic:cancel", "kind": "fixture.cancel",
                    "not_before": (now - datetime.timedelta(minutes=1)).isoformat(),
                    "deadline": (now + datetime.timedelta(minutes=5)).isoformat()}
            waiting = (store, "waiting-fixture", flow)
            pending = sync.event_arm(*waiting, **opts)
            snapshot = lambda: (store / "state.json").read_bytes()
            before = snapshot()
            with self.assertRaisesRegex(EngineError, "conflict"):
                sync.event_cancel(*waiting, revision=pending["revision"] + 1, expect_plan=pin)
            self.assertEqual(snapshot(), before)
            canceled = sync.event_cancel(*waiting, revision=pending["revision"], expect_plan=pin)
            self.assertEqual(canceled, {"id": waiting[1], "status": "canceled",
                                        "revision": pending["revision"] + 1, "plan_sha256": pin})
            before = snapshot()
            self.assertEqual(await async_client.event_status(*waiting[:2]), canceled)
            self.assertEqual(snapshot(), before)

            queued = (store, "queued-fixture", flow)
            pending = await async_client.event_arm(*queued, **opts)
            event.write_text(json.dumps({
                "specversion": "1.0", "id": "event-fixture", "source": opts["source"], "type": opts["kind"],
                "time": now.isoformat(), "data": {"n": (1 << 63)-1},
            }))
            staged = await async_client.event_signal(*queued, event, revision=pending["revision"], expect_plan=pin)
            self.assertTrue(staged["accepted"])
            self.assertIn(b"9223372036854775807", snapshot())
            before = snapshot()
            with self.assertRaisesRegex(EngineError, "invalid_version"):
                await async_client.event_cancel(*queued, revision=staged["revision"], expect_plan="0"*64)
            self.assertEqual(snapshot(), before)
            canceled = await async_client.event_cancel(*queued, revision=staged["revision"], expect_plan=pin)
            self.assertEqual(canceled, {"id": queued[1], "status": "canceled",
                                        "revision": staged["revision"] + 1, "plan_sha256": pin})
            self.assertNotIn(b"9223372036854775807", snapshot())
            before = snapshot()
            self.assertEqual(sync.event_status(*queued[:2]), canceled)
            with self.assertRaisesRegex(EngineError, "conflict"):
                await async_client.event_result(*queued[:2])
            self.assertEqual(sync.event_signal(*queued, event, revision=pending["revision"], expect_plan=pin),
                             {**canceled, "accepted": False})
            with self.assertRaisesRegex(EngineError, "conflict"):
                await async_client.event_cancel(*queued, revision=canceled["revision"], expect_plan=pin)
            self.assertEqual(snapshot(), before)
