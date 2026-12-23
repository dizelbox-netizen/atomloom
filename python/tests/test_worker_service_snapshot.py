import copy
import json
from pathlib import Path
from unittest import IsolatedAsyncioTestCase, TestCase
from unittest.mock import AsyncMock, patch

from atomloom import AsyncEngine, Engine, EngineError
from atomloom._worker_service_snapshot import REPLY_LIMIT, snapshot_report

PIN = "a" * 64
ARGS = ["watch-worker-service-status", str(Path("package.json").absolute()),
        "--expect-package", PIN, "--state-dir", str(Path("private-state").absolute())]


def report(status="running"):
    succeeded = status == "succeeded"
    return dict(schema=1, observation="committed_store_snapshot", store_revision=str(2**64 - 1),
                package_sha256=PIN, max_slots=2, ticks=2, schedule_succeeded=1, schedule_failed=1,
                last_slot=600, next_due=660, last_schedule_error=None, admitted=1,
                worker_succeeded=int(succeeded), worker_rejected=0, worker_canceled=0,
                worker_pending=int(not succeeded), target_settled=succeeded,
                worker_output_ports={"reading":"int64"},
                jobs=[dict(ordinal=1, tick=2, slot=600, job="s"+"1"*63,
                           plan_sha256="2"*64, task_sha256="3"*64, status=status,
                           attempt=1, max_attempts=2, code=None,
                           deadline_kind="none" if succeeded else "lease_until",
                           deadline=None if succeeded else "2000-02-29T00:00:00.123456789Z",
                           result_receipt={"bytes":28,"sha256":"4"*64} if succeeded else None)])


def wire(value):
    return json.dumps(value).encode()


class SnapshotSyncTests(TestCase):
    def test_one_read_no_dispatch_and_exact_revision(self):
        with patch("atomloom._worker_service_snapshot.read_process", return_value=wire(report())) as proc:
            obj = Engine("unused").watch_worker_service_status("private-state", "package.json", expect_package=PIN)
            proc.assert_called_once_with("unused", ARGS, Engine("unused").timeout, stdout_limit=REPLY_LIMIT)
        self.assertEqual(obj, report())
        self.assertEqual(obj["store_revision"], "18446744073709551615")

    def test_invalid_pin_never_starts(self):
        with patch("atomloom._worker_service_snapshot.read_process") as proc:
            with self.assertRaises(EngineError) as cm:
                Engine("unused").watch_worker_service_status("private-state", "package.json", expect_package=PIN.upper())
            self.assertEqual(cm.exception.code, "invalid_input")
            proc.assert_not_called()

    def test_bad_envelopes_are_redacted(self):
        for field, value in {"package_sha256":"b"*64, "store_revision":str(2**64), "ticks":True,
                             "worker_pending":0, "result":{"secret":"private"}}.items():
            with self.subTest(field=field), self.assertRaises(EngineError) as cm:
                snapshot_report(wire(dict(report(), **{field:value})), PIN)
            self.assertEqual(cm.exception.code, "invalid_engine_response")
            self.assertNotIn("private", str(cm.exception))
        for field, value in {"deadline":"2100-02-29T00:00:00Z", "deadline_kind":"retry_due",
                             "attempt":0, "tick":1, "result_receipt":{"bytes":28,"sha256":"4"*64}}.items():
            candidate = copy.deepcopy(report())
            candidate["jobs"][0][field] = value
            with self.subTest(field=field), self.assertRaises(EngineError):
                snapshot_report(wire(candidate), PIN)
        with self.assertRaises(EngineError):
            snapshot_report(b'{"schema":1,' + wire(report())[1:], PIN)
        self.assertEqual(snapshot_report(wire(report("succeeded")), PIN), report("succeeded"))


class SnapshotAsyncTests(IsolatedAsyncioTestCase):
    async def test_exact_one_read_and_error_redaction(self):
        e = AsyncEngine("unused")
        exchange = AsyncMock(return_value=(0, wire(report("succeeded")), b""))
        with patch.object(e, "_exchange", exchange):
            self.assertEqual(await e.watch_worker_service_status("private-state", "package.json", expect_package=PIN),
                             report("succeeded"))
            exchange.assert_awaited_once_with(ARGS, None, stdout_limit=REPLY_LIMIT)
        exchange = AsyncMock(return_value=(1, b"", b'{"code":"conflict","stage":"private","node":"secret"}'))
        with patch.object(e, "_exchange", exchange), self.assertRaises(EngineError) as cm:
            await e.watch_worker_service_status("private-state", "package.json", expect_package=PIN)
        self.assertEqual(cm.exception.code, "conflict")
        self.assertNotIn("private", str(cm.exception))
