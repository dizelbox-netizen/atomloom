import asyncio
import hashlib
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import AsyncMock, patch

from atomloom import (
    AsyncEngine, Engine, EngineError, WatchQueuedRecord, WatchQueuedTick, WatchWorkerReceipt,
)
from atomloom._watch_queued import WATCH_QUEUED_REPLY_LIMIT

BINARY = os.getenv("ATOMLOOM_TEST_BINARY")
OPTIONS = {"every_seconds": 10, "expect_plan": "a" * 64,
           "worker_document": "worker.json", "expect_worker_plan": "b" * 64,
           "worker_attempts": 2, "initial": "initial.json", "config": "config.json"}
SCHEDULE = """loom 1;
formula schedule_review;
input state: object;
input config: object;
input tick: int64;
input scheduled_at: int64;
output state = $inputs.state;
output result = $inputs.config;
"""
WORKER = """loom 1;
formula worker_review;
input n: int64;
output n = $inputs.n;
"""
FAILURE = """loom 1;
formula failed_schedule;
input state: object;
input config: object;
input tick: int64;
input scheduled_at: int64;
let missing = object.get_object@1.0.0(object=$inputs.state, field="missing");
output state = $inputs.state;
output result = $steps.missing;
"""


def good():
    record = {"job": "schedule_review", "binding": "c" * 64,
              "next_due": 110, "last_slot": 100, "ticks": 1,
              "succeeded": 1, "failed": 0, "state": {"minimum": -(1 << 63)},
              "last_result": {"n": (1 << 63) - 1}}
    key = json.dumps(["atomloom/scheduled-queue/job/v1", record["binding"], 100, 1],
                     separators=(",", ":")).encode("ascii")
    record["worker"] = {"job": "s" + hashlib.sha256(key).hexdigest()[:63],
                        "plan_sha256": OPTIONS["expect_worker_plan"], "task_sha256": "d" * 64}
    return {"ran": True, "record": record}


def nested_object(depth):
    result = (1 << 63) - 1
    for _ in range(depth):
        result = {"a": result}
    return result


def failed():
    record = good()["record"]
    record.pop("worker")
    record.update(succeeded=0, failed=1, error="failed", last_result=None)
    return {"ran": True, "record": record}


class WatchQueuedSDKTest(unittest.TestCase):
    def test_transport_is_explicit(self):
        engine = Engine("unused")
        with patch.object(engine, "_call", return_value=good()) as child:
            self.assertEqual(engine.watch_tick_enqueue_worker("store", "schedule.loom", **OPTIONS), good())
            child.assert_called_once_with([
                "watch", str(Path("schedule.loom").absolute()), "--once", "--state-dir",
                str(Path("store").absolute()), "--every", "10s", "--expect-plan", "a" * 64,
                "--initial", str(Path("initial.json").absolute()), "--config", str(Path("config.json").absolute()),
                "--enqueue-worker", str(Path("worker.json").absolute()), "--expect-worker-plan", "b" * 64,
                "--worker-attempts", "2",
            ], strict_json=True, stdout_limit=WATCH_QUEUED_REPLY_LIMIT)
        with patch.object(engine, "_call", return_value=good()) as child:
            with self.assertRaises(EngineError) as ordinary:
                engine.watch_tick("store", "schedule.loom", every_seconds=10, expect_plan="a" * 64)
            self.assertEqual(ordinary.exception.code, "invalid_engine_response")
            child.assert_called_once()

    def test_invalid_inputs_never_start_process(self):
        engine = Engine("unused")
        cases = [
            {"every_seconds": True}, {"every_seconds": 0}, {"expect_plan": "A" * 64},
            {"expect_worker_plan": "B" * 64}, {"expect_worker_plan": None},
            {"worker_attempts": False}, {"worker_attempts": 0}, {"worker_attempts": 17},
            {"worker_document": ""}, {"worker_document": "bad\x00path"},
            {"config": b"not-a-text-path"},
        ]
        for edits in cases:
            with self.subTest(edits=edits), patch.object(engine, "_call") as child:
                with self.assertRaises(EngineError) as bad:
                    engine.watch_tick_enqueue_worker("store", "schedule.loom", **dict(OPTIONS, **edits))
                self.assertEqual(bad.exception.code, "invalid_input")
                child.assert_not_called()

    def test_replay_and_failed_receipts(self):
        engine = Engine("unused")
        replay = good()
        replay["ran"] = False
        old_success = failed()
        old_success["record"].update(ticks=2, succeeded=1, failed=1, last_result={"n": (1 << 63) - 1})
        for fixture in (replay, failed(), old_success):
            with patch.object(engine, "_call", return_value=fixture):
                self.assertEqual(engine.watch_tick_enqueue_worker("store", "schedule.loom", **OPTIONS), fixture)

    def test_closed_receipt_shape_rejects_inconsistent_data(self):
        engine = Engine("unused")
        invalid = []
        for key, val in [
            ("job", "s" + "0" * 63), ("plan_sha256", "e" * 64),
            ("task_sha256", "D" * 64), ("status", "succeeded"),
        ]:
            value = good()
            value["record"]["worker"][key] = val
            invalid.append(value)
        for key, val in [
            ("ticks", True), ("succeeded", 0), ("last_slot", -1),
            ("next_due", 111), ("last_result", 21),
            ("last_result", {"n": 1 << 63}), ("last_result", {"n": 1.25}),
            ("last_result", {"n": "x" * (128 << 10)}), ("last_result", {"n": "\ud800"}),
            ("additional", "field"), ("error", "failed"),
        ]:
            value = good()
            value["record"][key] = val
            invalid.append(value)
        missing = good()
        missing["record"].pop("worker")
        invalid.append(missing)
        extra = failed()
        extra["record"]["worker"] = good()["record"]["worker"]
        invalid.append(extra)
        wrong = failed()
        wrong["record"]["error"] = "invented_code"
        invalid.append(wrong)
        wrong = failed()
        wrong["record"]["last_result"] = {}
        invalid.append(wrong)
        wrong = good()
        wrong["ran"] = 1
        invalid.append(wrong)
        for fixture in invalid:
            with patch.object(engine, "_call", return_value=fixture):
                with self.assertRaises(EngineError) as bad:
                    engine.watch_tick_enqueue_worker("store", "schedule.loom", **OPTIONS)
                self.assertEqual(bad.exception.code, "invalid_engine_response")

    def test_closed_depth_matches_native_record_root(self):
        engine = Engine("unused")
        value = good()
        value["record"]["state"] = nested_object(47)
        with patch.object(engine, "_call", return_value=value):
            self.assertEqual(engine.watch_tick_enqueue_worker("store", "schedule.loom", **OPTIONS), value)
        value["record"]["state"] = nested_object(48)
        with patch.object(engine, "_call", return_value=value):
            with self.assertRaises(EngineError) as bad:
                engine.watch_tick_enqueue_worker("store", "schedule.loom", **OPTIONS)
            self.assertEqual(bad.exception.code, "invalid_engine_response")

    def test_failed_first_slot_uses_initial_state_budget_only(self):
        engine = Engine("unused")
        value = failed()
        value["record"]["state"] = {"x": "a" * ((128 << 10) - 8)}
        self.assertEqual(len(json.dumps(value["record"]["state"], separators=(",", ":"))), 128 << 10)
        with patch.object(engine, "_call", return_value=value):
            self.assertEqual(engine.watch_tick_enqueue_worker("store", "schedule.loom", **OPTIONS), value)
        value["record"]["state"]["x"] += "a"
        with patch.object(engine, "_call", return_value=value):
            with self.assertRaises(EngineError) as bad:
                engine.watch_tick_enqueue_worker("store", "schedule.loom", **OPTIONS)
            self.assertEqual(bad.exception.code, "invalid_engine_response")
        # A success or failed slot preserving an earlier success must still
        # enforce the compound successful-state/result budget.
        for record in (good(), failed()):
            if "error" in record["record"]:
                record["record"].update(ticks=2, succeeded=1, last_result={"n": 1})
            record["record"]["state"] = {"x": "a" * ((128 << 10) - 8)}
            with patch.object(engine, "_call", return_value=record):
                with self.assertRaises(EngineError) as bad:
                    engine.watch_tick_enqueue_worker("store", "schedule.loom", **OPTIONS)
                self.assertEqual(bad.exception.code, "invalid_engine_response")

    def test_async_transport_and_no_implicit_retry(self):
        async def test():
            engine = AsyncEngine("unused")
            with patch.object(engine, "_local_command", new_callable=AsyncMock) as child:
                child.return_value = good()
                self.assertEqual(await engine.watch_tick_enqueue_worker("store", "schedule.loom", **OPTIONS), good())
                child.assert_awaited_once()
                self.assertEqual(child.call_args.kwargs, {"strict_json": True})
            with patch.object(engine, "_local_command", new_callable=AsyncMock) as child:
                child.side_effect = EngineError("conflict")
                with self.assertRaises(EngineError) as conflict:
                    await engine.watch_tick_enqueue_worker("store", "schedule.loom", **OPTIONS)
                self.assertEqual(conflict.exception.code, "conflict")
                child.assert_awaited_once()
            with patch.object(engine, "_local_command", new_callable=AsyncMock) as child:
                child.side_effect = asyncio.CancelledError()
                with self.assertRaises(asyncio.CancelledError):
                    await engine.watch_tick_enqueue_worker("store", "schedule.loom", **OPTIONS)
                child.assert_awaited_once()
            with patch.object(engine, "_local_command", new_callable=AsyncMock) as child:
                with self.assertRaises(EngineError):
                    await engine.watch_tick_enqueue_worker("store", "schedule.loom",
                                                          **dict(OPTIONS, worker_attempts=True))
                child.assert_not_awaited()
        asyncio.run(test())
        engine = Engine("unused")
        for code in ("invalid_version", "source_unavailable", "conflict", "canceled", "deadline", "output_limit"):
            with patch.object(engine, "_call", side_effect=EngineError(code)) as child:
                with self.assertRaises(EngineError) as error:
                    engine.watch_tick_enqueue_worker("store", "schedule.loom", **OPTIONS)
                self.assertEqual(error.exception.code, code)
                child.assert_called_once()

    @unittest.skipUnless(BINARY and sys.platform.startswith(("darwin", "linux", "freebsd")),
                         "reviewed local Unix scheduler binary needed")
    def test_native_explicit_admission_reopen_worker_and_result(self):
        binary = Path(BINARY).resolve(strict=True)
        engine = Engine(binary)
        with tempfile.TemporaryDirectory(prefix="atomloom-sdk-watch-queued-") as scratch:
            root = Path(scratch)
            store, schedule = root / "store", root / "schedule.loom"
            worker_doc, initial, config = root / "worker.json", root / "initial.json", root / "config.json"
            schedule.write_text(SCHEDULE, encoding="utf-8")
            worker = engine.compile_text(WORKER)
            worker_doc.write_text(json.dumps(worker["formula"]), encoding="utf-8")
            initial.write_text(json.dumps({"minimum": -(1 << 63)}), encoding="utf-8")
            config.write_text(json.dumps({"n": (1 << 63) - 1}), encoding="utf-8")
            options = {"every_seconds": 30 * 86400, "expect_plan": engine.compile_text(SCHEDULE)["plan_hash"],
                       "worker_document": worker_doc, "expect_worker_plan": worker["plan_hash"],
                       "worker_attempts": 2, "initial": initial, "config": config}
            for changes in ({"expect_plan": "0" * 64}, {"expect_worker_plan": "0" * 64}):
                with self.assertRaises(EngineError) as wrong:
                    engine.watch_tick_enqueue_worker(store, schedule, **dict(options, **changes))
                self.assertEqual(wrong.exception.code, "invalid_version")
                self.assertFalse(store.exists())
            first = engine.watch_tick_enqueue_worker(store, schedule, **options)
            self.assertTrue(first["ran"])
            self.assertEqual(first["record"]["state"], {"minimum": -(1 << 63)})
            self.assertEqual(first["record"]["last_result"], {"n": (1 << 63) - 1})
            pin = first["record"]["worker"]
            identity = {"expect_plan": pin["plan_sha256"], "expect_task": pin["task_sha256"]}
            self.assertEqual(engine.queue_match_job(store, pin["job"], **identity).status, "queued")
            with self.assertRaises(EngineError) as pending:
                engine.queue_result_pinned(store, pin["job"], **identity)
            self.assertEqual(pending.exception.code, "temporary")
            checkpoint = (store / "state.json").read_bytes()
            with self.assertRaises(EngineError) as changed_policy:
                engine.watch_tick_enqueue_worker(store, schedule, **dict(options, worker_attempts=3))
            self.assertEqual(changed_policy.exception.code, "conflict")
            config.write_text('{"n":123}', encoding="utf-8")
            with self.assertRaises(EngineError) as changed_config:
                engine.watch_tick_enqueue_worker(store, schedule, **options)
            self.assertEqual(changed_config.exception.code, "conflict")
            config.write_text(json.dumps({"n": (1 << 63) - 1}), encoding="utf-8")
            self.assertEqual((store / "state.json").read_bytes(), checkpoint)

            async def replay():
                sdk = AsyncEngine(binary)
                self.assertEqual(await sdk.watch_tick_enqueue_worker(store, schedule, **options),
                                 {"ran": False, "record": first["record"]})
                self.assertEqual((await sdk.queue_match_job(store, pin["job"], **identity)).status, "queued")

            asyncio.run(replay())
            self.assertEqual((store / "state.json").read_bytes(), checkpoint)

            async def fresh_async_admission():
                sdk = AsyncEngine(binary)
                async_store = root / "async-store"
                opened = await sdk.watch_tick_enqueue_worker(async_store, schedule, **options)
                self.assertTrue(opened["ran"])
                proof = opened["record"]["worker"]
                matched = await sdk.queue_match_job(
                    async_store, proof["job"], expect_plan=proof["plan_sha256"], expect_task=proof["task_sha256"])
                self.assertEqual((matched.status, matched.attempt), ("queued", 0))
                snapshot = (async_store / "state.json").read_bytes()
                self.assertEqual(await sdk.watch_tick_enqueue_worker(async_store, schedule, **options),
                                 {"ran": False, "record": opened["record"]})
                self.assertEqual((async_store / "state.json").read_bytes(), snapshot)

            asyncio.run(fresh_async_admission())
            # The SDK did not run the Worker; the owner explicitly invokes the
            # existing local CLI and discards the output before reading a pin.
            child = subprocess.run([binary, "queue-run", "--dir", store, "--node", "local-a", "--limit", "1"],
                                   stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL,
                                   stderr=subprocess.PIPE, timeout=15)
            self.assertEqual(child.returncode, 0, child.stderr)
            result = engine.queue_result_pinned(store, pin["job"], **identity)
            self.assertEqual((result.status, result.attempt, result.result),
                             ("succeeded", 1, {"n": (1 << 63) - 1}))
            after = (store / "state.json").read_bytes()
            self.assertEqual(engine.watch_tick_enqueue_worker(store, schedule, **options),
                             {"ran": False, "record": first["record"]})
            self.assertEqual((store / "state.json").read_bytes(), after)
            self.assertEqual(engine.queue_match_job(store, pin["job"], **identity).status, "succeeded")

            failed_schedule, failed_store = root / "failed.loom", root / "failed-store"
            failed_schedule.write_text(FAILURE, encoding="utf-8")
            failure = engine.watch_tick_enqueue_worker(
                failed_store, failed_schedule, **dict(options, expect_plan=engine.compile_text(FAILURE)["plan_hash"]))
            self.assertTrue(failure["ran"])
            self.assertEqual(failure["record"]["failed"], 1)
            self.assertIn("error", failure["record"])
            self.assertNotIn("worker", failure["record"])
            with self.assertRaises(EngineError) as absent:
                engine.queue_status(failed_store)
            self.assertEqual(absent.exception.code, "source_unavailable")


    @unittest.skipUnless(BINARY and sys.platform.startswith(("darwin", "linux", "freebsd")),
                         "reviewed local Unix scheduler binary needed")
    def test_native_nested_state_boundary(self):
        binary = Path(BINARY).resolve(strict=True)
        engine = Engine(binary)
        with tempfile.TemporaryDirectory(prefix="atomloom-sdk-watch-depth-") as scratch:
            root = Path(scratch)
            schedule, worker_doc = root / "schedule.loom", root / "worker.json"
            initial, config = root / "initial.json", root / "config.json"
            schedule.write_text(SCHEDULE, encoding="utf-8")
            worker = engine.compile_text(WORKER)
            worker_doc.write_text(json.dumps(worker["formula"]), encoding="utf-8")
            config.write_text('{"n":1}', encoding="utf-8")
            options = {"every_seconds": 30 * 86400, "expect_plan": engine.compile_text(SCHEDULE)["plan_hash"],
                       "worker_document": worker_doc, "expect_worker_plan": worker["plan_hash"],
                       "worker_attempts": 2, "initial": initial, "config": config}

            initial.write_text(json.dumps(nested_object(47)), encoding="utf-8")
            store = root / "accepted-depth47"
            first = engine.watch_tick_enqueue_worker(store, schedule, **options)
            self.assertTrue(first["ran"])
            self.assertEqual(first["record"]["state"], nested_object(47))
            self.assertIn("worker", first["record"])
            checkpoint = (store / "state.json").read_bytes()

            async def replay():
                sdk = AsyncEngine(binary)
                again = await sdk.watch_tick_enqueue_worker(store, schedule, **options)
                self.assertEqual(again, {"ran": False, "record": first["record"]})

            asyncio.run(replay())
            self.assertEqual((store / "state.json").read_bytes(), checkpoint)

            # Native Record, rather than the SDK, owns the depth ceiling.
            # A 48-layer initial object can exceed it when nested inside Record.
            # Do not promise that a native error happened before a durable commit.
            initial.write_text(json.dumps(nested_object(48)), encoding="utf-8")
            child = subprocess.run([
                binary, "watch", schedule, "--once", "--state-dir", root / "native-depth48",
                "--every", f"{options['every_seconds']}s", "--expect-plan", options["expect_plan"],
                "--initial", initial, "--config", config, "--enqueue-worker", worker_doc,
                "--expect-worker-plan", options["expect_worker_plan"], "--worker-attempts", "2",
            ], stdin=subprocess.DEVNULL, capture_output=True, timeout=15)
            self.assertNotEqual(child.returncode, 0)
            self.assertFalse(child.stdout)
            native_code = json.loads(child.stderr)["code"]
            self.assertEqual(native_code, "conflict")
            with self.assertRaises(EngineError) as bad:
                engine.watch_tick_enqueue_worker(root / "sdk-depth48", schedule, **options)
            self.assertEqual(bad.exception.code, native_code)


    @unittest.skipUnless(BINARY and sys.platform.startswith(("darwin", "linux", "freebsd")),
                         "reviewed local Unix scheduler binary needed")
    def test_native_failed_initial_state_exact_byte_cap(self):
        binary = Path(BINARY).resolve(strict=True)
        engine = Engine(binary)
        with tempfile.TemporaryDirectory(prefix="atomloom-sdk-watch-state-budget-") as scratch:
            root = Path(scratch)
            failure, success, worker_doc = root / "failed.loom", root / "success.loom", root / "worker.json"
            initial, config = root / "initial.json", root / "config.json"
            failure.write_text(FAILURE, encoding="utf-8")
            success.write_text(SCHEDULE, encoding="utf-8")
            worker = engine.compile_text(WORKER)
            worker_doc.write_text(json.dumps(worker["formula"]), encoding="utf-8")
            config.write_text('{"n":1}', encoding="utf-8")
            large = {"x": "a" * ((128 << 10) - 8)}
            initial.write_text(json.dumps(large, separators=(",", ":")), encoding="utf-8")
            self.assertEqual(initial.stat().st_size, 128 << 10)
            options = {"every_seconds": 30 * 86400, "expect_plan": engine.compile_text(FAILURE)["plan_hash"],
                       "worker_document": worker_doc, "expect_worker_plan": worker["plan_hash"],
                       "worker_attempts": 2, "initial": initial, "config": config}
            store = root / "first-failed"
            tick = engine.watch_tick_enqueue_worker(store, failure, **options)
            self.assertTrue(tick["ran"])
            self.assertEqual(tick["record"]["state"], large)
            self.assertEqual(tick["record"]["succeeded"], 0)
            self.assertIsNone(tick["record"]["last_result"])
            self.assertNotIn("worker", tick["record"])
            checkpoint = (store / "state.json").read_bytes()

            async def replay():
                sdk = AsyncEngine(binary)
                again = await sdk.watch_tick_enqueue_worker(store, failure, **options)
                self.assertEqual(again, {"ran": False, "record": tick["record"]})

            asyncio.run(replay())
            self.assertEqual((store / "state.json").read_bytes(), checkpoint)

            # A normally successful schedule with this large state cannot
            # fit the native compound state/result budget, so it produces
            # a failed limit slot preserving initial state, not an admission.
            overpair = engine.watch_tick_enqueue_worker(
                root / "compound-limit", success,
                **dict(options, expect_plan=engine.compile_text(SCHEDULE)["plan_hash"]))
            self.assertEqual(overpair["record"]["error"], "limit")
            self.assertEqual(overpair["record"]["state"], large)
            self.assertIsNone(overpair["record"]["last_result"])
            self.assertNotIn("worker", overpair["record"])

            exact_pair_state = {"x": "a" * ((128 << 10) - 18)}
            initial.write_text(json.dumps(exact_pair_state, separators=(",", ":")), encoding="utf-8")
            self.assertEqual(len(json.dumps([exact_pair_state, {"n": 1}], separators=(",", ":"))), 128 << 10)
            exact_pair_store = root / "exact-compound-cap"
            success_options = dict(options, expect_plan=engine.compile_text(SCHEDULE)["plan_hash"])
            admitted = engine.watch_tick_enqueue_worker(exact_pair_store, success, **success_options)
            self.assertTrue(admitted["ran"])
            self.assertIn("worker", admitted["record"])
            self.assertEqual(admitted["record"]["state"], exact_pair_state)
            self.assertEqual(admitted["record"]["last_result"], {"n": 1})
            exact_bytes = (exact_pair_store / "state.json").read_bytes()
            self.assertEqual(engine.watch_tick_enqueue_worker(exact_pair_store, success, **success_options),
                             {"ran": False, "record": admitted["record"]})
            self.assertEqual((exact_pair_store / "state.json").read_bytes(), exact_bytes)

            exact_pair_state["x"] += "a"
            initial.write_text(json.dumps(exact_pair_state, separators=(",", ":")), encoding="utf-8")
            self.assertEqual(len(json.dumps([exact_pair_state, {"n": 1}], separators=(",", ":"))), (128 << 10) + 1)
            overflow = engine.watch_tick_enqueue_worker(root / "over-compound-cap", success, **success_options)
            self.assertEqual(overflow["record"]["error"], "limit")
            self.assertNotIn("worker", overflow["record"])

            large["x"] += "a"
            initial.write_text(json.dumps(large, separators=(",", ":")), encoding="utf-8")
            self.assertEqual(initial.stat().st_size, (128 << 10) + 1)
            invalid_path = root / "over-initial-cap"
            with self.assertRaises(EngineError) as bad:
                engine.watch_tick_enqueue_worker(invalid_path, failure, **options)
            self.assertEqual(bad.exception.code, "limit")
            self.assertFalse(invalid_path.exists())
