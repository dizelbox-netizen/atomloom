import asyncio
import hashlib
import json
import os
from pathlib import Path
import signal
import subprocess
import sys
import tempfile
import threading
import time
import unittest
from unittest.mock import patch

from atomloom import AsyncEngine, Engine, EngineError, WatchWorkerServiceReport
from atomloom._watch_worker_service import service_report
from atomloom._bounded_cli import read_process

BINARY = os.getenv("ATOMLOOM_TEST_BINARY")
SCHEDULE = """loom 1;
formula sdk_service;
input state: object;
input config: object;
input tick: int64;
input scheduled_at: int64;
let n = object.get_int64@1.0.0(object=$inputs.state, field="n");
let next = integer.add@1.0.0(left=$steps.n, right=1);
let state = object.set_int64@1.0.0(object=$inputs.state, field="n", value=$steps.next);
output state = $steps.state;
output result = $steps.state;
"""
WORKER = """loom 1;
formula sdk_worker;
input n: int64;
output value = $inputs.n;
"""
MAX = (1 << 63) - 1
REPORT = dict(reason="target_reached", max_slots=2, ticks=2, schedule_succeeded=2,
              schedule_failed=0, admitted=2, worker_succeeded=2, worker_rejected=0,
              worker_canceled=0)


def opts(root):
    return dict(every_seconds=1, initial=root / "initial.json", config=root / "config.json",
                expect_plan="a" * 64, worker_document=root / "worker.json",
                expect_worker_plan="b" * 64, worker_attempts=2, node="local-a",
                max_slots=2, wall_timeout_seconds=10)


def state(store):
    raw = (store / "state.json").read_bytes()
    return raw, json.loads(raw)["Body"]["Data"]


def native_fixture(root, worker_source=WORKER):
    def call(*a):
        r = subprocess.run([BINARY, *map(str, a)], capture_output=True, timeout=10)
        assert r.returncode == 0 and not r.stderr, r
        return json.loads(r.stdout)
    flow = root / "service.loom"
    worker = root / "worker.loom"
    flow.write_text(SCHEDULE)
    worker.write_text(worker_source)
    data = opts(root)
    data["expect_plan"] = call("contract-text", flow)["plan_hash"]
    data["expect_worker_plan"] = call("contract-text", worker)["plan_hash"]
    data["worker_document"].write_text(json.dumps(call("compile-text", worker)))
    data["initial"].write_text(json.dumps({"n": MAX - 2}))
    data["config"].write_text("{}")
    return flow, data


def assert_results(test, store, expected=(MAX - 1, MAX), first_attempt=1, diagnostics=0):
    raw, data = state(store)
    admission = data["jobs/worker-service/v1"]["admissions"]
    test.assertEqual(len(admission), 2)
    for item, want, attempt in zip(admission, expected, (first_attempt, 1)):
        pin = item["pin"]
        # Read exact persisted result through ordinary pinned CLI. The service
        # report itself intentionally does not contain identity or values.
        r = subprocess.run(
            [BINARY, "queue-result-pinned", "--dir", str(store), "--job", pin["job"],
             "--expect-plan", pin["plan_sha256"], "--expect-task", pin["task_sha256"]],
            capture_output=True, timeout=10,
        )
        test.assertEqual(r.returncode, 0)
        result = json.loads(r.stdout)
        exact = {"value": want}
        for j in range(diagnostics):
            exact[f"diagnostic_{j}"] = {"count":128,"pair_count":8128,
                                          "slope":{"numerator":"2","denominator":"1"}}
        test.assertEqual(result["result"], exact)
        test.assertEqual(result["attempt"], attempt)
    test.assertEqual((store / "state.json").read_bytes(), raw)
    return raw


@unittest.skipUnless(os.name == "posix", "owner-local service is POSIX")
class WorkerServiceSDKTest(unittest.TestCase):
    def test_exact_arguments_and_no_preopen(self):
        root = Path("/nonexistent/synthetic-owner")
        options = opts(root)
        with patch("atomloom._watch_worker_service.run_service", return_value=REPORT) as launch:
            self.assertEqual(Engine("unused", timeout=1).watch_worker_service(
                root / "store", root / "flow.loom", **options), REPORT)
            launch.assert_called_once_with("unused", [
                "watch-worker-service", str(root / "flow.loom"), "--state-dir", str(root / "store"),
                "--every", "1s", "--initial", str(root / "initial.json"), "--config", str(root / "config.json"),
                "--expect-plan", "a" * 64, "--enqueue-worker", str(root / "worker.json"),
                "--expect-worker-plan", "b" * 64, "--worker-attempts", "2", "--node", "local-a",
                "--max-slots", "2"], 10.0, 2)
        self.assertIn("worker_canceled", WatchWorkerServiceReport.__annotations__)

    def test_invalid_options_do_not_launch(self):
        root = Path("/nonexistent/synthetic-owner")
        for edits in (
            {"expect_plan": "A" * 64}, {"expect_worker_plan": "B" * 64}, {"max_slots": True},
            {"max_slots": 33}, {"node": "other"}, {"every_seconds": 0}, {"every_seconds": True},
            {"worker_attempts": False}, {"worker_attempts": 17}, {"wall_timeout_seconds": True},
            {"wall_timeout_seconds": float("nan")}, {"wall_timeout_seconds": 301},
            {"wall_timeout_seconds": 0}, {"initial": "relative.json"}, {"config": None},
            {"worker_document": "/bad\x00path"},
        ):
            with self.subTest(edits=edits), patch("atomloom._watch_worker_service.run_service") as launch:
                with self.assertRaises(EngineError) as e:
                    Engine("unused").watch_worker_service(root/"store", root/"formula", **dict(opts(root), **edits))
                self.assertEqual(e.exception.code, "invalid_input")
                launch.assert_not_called()

    def test_nondefault_sigchld_refuses_without_spawn_or_signal(self):
        prior=signal.getsignal(signal.SIGCHLD)
        root=Path("/nonexistent/synthetic-owner")
        try:
            for handler in (signal.SIG_IGN, lambda signum, frame: None):
                signal.signal(signal.SIGCHLD, handler)
                with patch("atomloom._bounded_cli.subprocess.Popen") as spawn, \
                     patch("atomloom._bounded_cli.os.killpg") as group:
                    with self.assertRaises(EngineError) as error:
                        Engine("unused").watch_worker_service(root/"store",root/"formula",**opts(root))
                    self.assertEqual(error.exception.code,"policy_denied")
                    # The transport repeats the check immediately before
                    # launch even if invoked apart from the public wrapper.
                    with self.assertRaises(EngineError) as error:
                        read_process("unused",[],1,stdout_limit=1,owned_service=True)
                    self.assertEqual(error.exception.code,"policy_denied")
                    spawn.assert_not_called(); group.assert_not_called()
                # Default legacy collector path has no new SIGCHLD gate.
                with patch("atomloom._bounded_cli.subprocess.Popen",side_effect=OSError) as spawn:
                    with self.assertRaises(EngineError) as error:
                        read_process("unused",[],1,stdout_limit=1)
                    self.assertEqual(error.exception.code,"engine_unavailable")
                    spawn.assert_called_once()
        finally:
            signal.signal(signal.SIGCHLD,prior)

    def test_closed_exact_terminal_receipt(self):
        self.assertEqual(service_report(json.dumps(REPORT).encode(), 2), REPORT)
        failure = dict(REPORT, schedule_succeeded=0, schedule_failed=2, admitted=0, worker_succeeded=0)
        self.assertEqual(service_report(json.dumps(failure).encode(), 2), failure)
        mixed = dict(REPORT, worker_succeeded=0, worker_rejected=1, worker_canceled=1)
        self.assertEqual(service_report(json.dumps(mixed).encode(), 2), mixed)
        bad = [dict(REPORT, reason="running"), dict(REPORT, ticks=1), dict(REPORT, max_slots=1),
               dict(REPORT, admitted=1), dict(REPORT, worker_canceled=1), dict(REPORT, worker_succeeded=True),
               dict(REPORT, schedule_failed=-1), dict(REPORT, ticks=2.0), dict(REPORT, worker_succeeded=1<<63),
               dict(REPORT, extra=None), {k:v for k,v in REPORT.items() if k!="admitted"}]
        wires = [json.dumps(v).encode() for v in bad] + [b'{"reason":"target_reached","reason":"target_reached"}', b"{}{}", b"\xff"]
        for raw in wires:
            with self.assertRaises(EngineError) as e:
                service_report(raw, 2)
            self.assertEqual(e.exception.code, "invalid_engine_response")

    def test_native_error_partial_stdout_and_bounds(self):
        with tempfile.TemporaryDirectory(prefix="sdk-service-receipts-") as temp:
            root = Path(temp)
            fake = root / "fake"
            for body, code in (
                ('print("x"*4097)', "output_limit"),
                ('print("unexpected");print(\'{"code":"conflict"}\',file=sys.stderr);sys.exit(1)', "invalid_engine_response"),
                ('print(\'{"code":"conflict"}\',file=sys.stderr);sys.exit(1)', "conflict"),
            ):
                fake.write_text("#!" + sys.executable + "\nimport sys\n" + body + "\n")
                fake.chmod(0o700)
                with self.assertRaises(EngineError) as e:
                    Engine(fake).watch_worker_service(root/"store", root/"schedule", **opts(root))
                self.assertEqual(e.exception.code, code)
                self.assertFalse((root/"store").exists())

    @unittest.skipUnless(BINARY, "native CLI needed")
    def test_actual_sync_exact_and_absolute_replay(self):
        with tempfile.TemporaryDirectory(prefix="sdk-service-sync-") as temp:
            root = Path(temp)
            flow, data = native_fixture(root)
            store = root / "store"
            engine = Engine(BINARY, timeout=0.1)  # explicit service deadline is independent
            for edits in ({"expect_plan": "0"*64}, {"expect_worker_plan": "0"*64}):
                with self.assertRaises(EngineError) as e:
                    engine.watch_worker_service(store, flow, **dict(data, **edits))
                self.assertEqual(e.exception.code, "invalid_version")
                self.assertFalse(store.exists())
            self.assertEqual(engine.watch_worker_service(store, flow, **data), REPORT)
            raw = assert_results(self, store)
            self.assertEqual(engine.watch_worker_service(store, flow, **data), REPORT)
            self.assertEqual((store/"state.json").read_bytes(), raw)
            for edits in ({"max_slots":3}, {"node":"local-b"}, {"worker_attempts":1}):
                with self.assertRaises(EngineError) as e:
                    engine.watch_worker_service(store, flow, **dict(data, **edits))
                self.assertEqual(e.exception.code, "conflict")
                self.assertEqual((store/"state.json").read_bytes(), raw)

    @unittest.skipUnless(BINARY, "native CLI needed")
    def test_actual_timeout_with_prior_commit_then_reopen(self):
        with tempfile.TemporaryDirectory(prefix="sdk-service-timeout-") as temp:
            root = Path(temp)
            flow, data = native_fixture(root)
            store = root / "store"
            engine = Engine(BINARY)
            settings = dict(data, every_seconds=5)
            started = time.monotonic()
            with self.assertRaises(EngineError) as e:
                engine.watch_worker_service(store, flow, **dict(settings, wall_timeout_seconds=1))
            self.assertEqual(e.exception.code, "deadline")
            self.assertLess(time.monotonic()-started, 5)
            raw, saved = state(store)
            self.assertEqual(saved["jobs/v1/sdk_service"]["ticks"], 1)
            self.assertEqual(engine.watch_worker_service(store, flow, **settings), REPORT)
            assert_results(self, store)


@unittest.skipUnless(os.name == "posix", "owner-local service is POSIX")
class AsyncWorkerServiceSDKTest(unittest.IsolatedAsyncioTestCase):
    async def test_nondefault_sigchld_async_refuses_before_launch(self):
        prior=signal.getsignal(signal.SIGCHLD)
        root=Path("/nonexistent/synthetic-owner")
        engine=AsyncEngine("unused",parallelism=1)
        try:
            for handler in (signal.SIG_IGN, lambda signum, frame: None):
                signal.signal(signal.SIGCHLD, handler)
                with patch("atomloom._bounded_cli.subprocess.Popen") as spawn, \
                     patch("atomloom._bounded_cli.os.killpg") as group:
                    with self.assertRaises(EngineError) as error:
                        await engine.watch_worker_service(root/"store",root/"formula",**opts(root))
                    self.assertEqual(error.exception.code,"policy_denied")
                    spawn.assert_not_called();group.assert_not_called()
                    self.assertEqual(engine._slots._value,1)
        finally:
            signal.signal(signal.SIGCHLD,prior)

    @unittest.skipUnless(BINARY, "native CLI needed")
    async def test_actual_sync_async_parity(self):
        with tempfile.TemporaryDirectory(prefix="sdk-service-async-") as temp:
            root=Path(temp); flow,data=native_fixture(root); store=root/"store"
            engine=AsyncEngine(BINARY, parallelism=1, timeout=0.1)
            self.assertEqual(await engine.watch_worker_service(store,flow,**data), REPORT)
            raw=assert_results(self,store)
            self.assertEqual(await engine.watch_worker_service(store,flow,**data),REPORT)
            self.assertEqual((store/"state.json").read_bytes(),raw)

    @unittest.skipUnless(BINARY and sys.platform.startswith("linux") and
                         hasattr(os, "pidfd_open") and hasattr(signal, "pidfd_send_signal"),
                         "actual Linux child identity and lease recovery")
    async def test_actual_cancel_inflight_child_and_manual_recovery(self):
        def children(pid):
            found = set()
            entries = list(Path(f"/proc/{pid}/task").glob("*/children"))
            if entries:
                for entry in entries:
                    try: found.update(int(x) for x in entry.read_text().split())
                    except (OSError, ValueError): pass
            else:
                # Linux procfs may omit task/children (kernel configuration).
                # Only the parent PID field is read from the process table;
                # subsequent cmdline/PID-fd checks are of our own descendants.
                for entry in Path("/proc").iterdir():
                    if not entry.name.isdecimal():
                        continue
                    try:
                        fields = (entry/"stat").read_text().rsplit(") ",1)[1].split()
                        if int(fields[1])==pid:
                            found.add(int(entry.name))
                    except (OSError, ValueError, IndexError):
                        pass
            return found

        def argv(pid):
            try: return Path(f"/proc/{pid}/cmdline").read_bytes().split(b"\x00")
            except OSError: return []

        def process_state(pid):
            try: return Path(f"/proc/{pid}/stat").read_text().split(") ",1)[1].split()[0]
            except OSError: return None

        with tempfile.TemporaryDirectory(prefix="sdk-service-native-cancel-") as temp:
            root = Path(temp)
            # A valid but deliberately longer pure stock computation gives
            # the independent observer time to capture the real invoke child.
            # Every visible diagnostic output also has an exact oracle.
            rows = json.dumps([{"x": i, "y": 2*i} for i in range(128)], separators=(",",":"))
            diagnostics = 16
            source = 'loom 1;\nformula sdk_worker;\ninput n: int64;\n'
            source += 'let rows = json.decode_records@1.0.0(text='+json.dumps(rows)+');\n'
            for j in range(diagnostics):
                source += f'let slope_{j} = metrics.theil_sen_slope_int@1.0.0(rows=$steps.rows,x="x",y="y");\n'
            source += 'output value = $inputs.n;\n'
            for j in range(diagnostics):
                source += f'output diagnostic_{j} = $steps.slope_{j};\n'
            flow, data = native_fixture(root, source)
            engine = AsyncEngine(BINARY, parallelism=1)
            captured = None
            settings = dict(data, every_seconds=1, wall_timeout_seconds=30)
            for attempt in range(5):
                store = root / f"store-{attempt}"
                task = asyncio.create_task(engine.watch_worker_service(store, flow, **settings))
                try:
                    for _ in range(1000):
                        if task.done():
                            break
                        for service in children(os.getpid()):
                            ac = argv(service)
                            if b"watch-worker-service" not in ac or os.fsencode(store) not in ac:
                                continue
                            try:
                                if os.getpgid(service) != service:
                                    continue
                            except ProcessLookupError:
                                continue
                            for child in children(service):
                                if argv(child)[1:2] != [b"invoke"]:
                                    continue
                                try:
                                    fd = os.pidfd_open(child)
                                except ProcessLookupError:
                                    continue
                                try:
                                    # Re-check identity after opening PID fd;
                                    # only signal the actual owned native child.
                                    if (argv(child)[1:2] != [b"invoke"] or
                                            os.getpgid(child) != service or child not in children(service)):
                                        continue
                                    signal.pidfd_send_signal(fd, signal.SIGSTOP)
                                    for _ in range(50):
                                        if process_state(child) in ("T","t"):
                                            break
                                        await asyncio.sleep(.001)
                                    if process_state(child) not in ("T","t"):
                                        continue
                                    _,saved = state(store)
                                    pins = saved["jobs/worker-service/v1"]["admissions"]
                                    first = saved["workerqueue/v1/job/"+pins[0]["pin"]["job"]]
                                    if len(pins)==1 and first["Status"]=="running" and first["Attempt"]==1:
                                        captured=(store,service,child)
                                        break
                                    signal.pidfd_send_signal(fd, signal.SIGCONT)
                                except (ProcessLookupError,OSError,KeyError):
                                    try:signal.pidfd_send_signal(fd,signal.SIGCONT)
                                    except OSError:pass
                                finally:os.close(fd)
                            if captured:break
                        if captured:break
                        await asyncio.sleep(.001)
                finally:
                    if not task.done():
                        task.cancel()
                        await asyncio.sleep(.05)
                        task.cancel()
                        try: await asyncio.wait_for(task,4)
                        except asyncio.CancelledError: pass
                    elif not task.cancelled():
                        task.result()
                if captured:break
            self.assertIsNotNone(captured,"could not capture a real stock invoke child")
            store,service,child=captured
            self.assertIsNone(process_state(service),"direct service not reaped")
            self.assertIsNone(process_state(child),"stock invoke child not reaped")
            _,saved=state(store)
            first=saved["jobs/worker-service/v1"]["admissions"][0]["pin"]["job"]
            self.assertEqual(saved["workerqueue/v1/job/"+first]["Status"],"running")
            self.assertEqual(saved["jobs/v1/sdk_service"]["ticks"],1)
            # No background retry; the owner explicitly resumes identical pins.
            self.assertEqual(await engine.watch_worker_service(store,flow,**settings),REPORT)
            assert_results(self,store,first_attempt=2,diagnostics=diagnostics)
            self.assertEqual(engine._slots._value,1)

    async def test_repeated_cancel_stops_only_owned_group(self):
        # A fake stock-shaped CLI owns a child which ignores TERM; both stay
        # alive so the direct child PID is held until group KILL. A separately
        # started session is not part of the owned group.
        with tempfile.TemporaryDirectory(prefix="sdk-service-owned-group-") as temp:
            root=Path(temp); fake=root/"fake"; marker=root/"pids.json"
            fake.write_text("#!"+sys.executable+"\nimport json,os,signal,subprocess,sys,time\n"
                            "signal.signal(signal.SIGTERM,signal.SIG_IGN)\n"
                            "child=subprocess.Popen([sys.executable,'-c','import signal,time;signal.signal(signal.SIGTERM,signal.SIG_IGN);time.sleep(30)'])\n"
                            f"open({str(marker)!r},'w').write(json.dumps([os.getpid(),child.pid,os.getpgid(0)]))\n"
                            "time.sleep(30)\n")
            fake.chmod(0o700)
            other=subprocess.Popen([sys.executable,"-c","import time;time.sleep(30)"],start_new_session=True)
            engine=AsyncEngine(fake, parallelism=1)
            task=asyncio.create_task(engine.watch_worker_service(root/"store",root/"formula",**opts(root)))
            try:
                for _ in range(200):
                    if marker.exists():
                        try: p,c,g=json.loads(marker.read_bytes());break
                        except (OSError,ValueError):pass
                    await asyncio.sleep(.01)
                else: self.fail("no owned process fixture")
                self.assertEqual(p,g)
                self.assertEqual(os.getpgid(c),g)
                self.assertNotEqual(os.getpgid(other.pid),g)
                task.cancel()
                await asyncio.sleep(.1)
                task.cancel()
                with self.assertRaises(asyncio.CancelledError):
                    await asyncio.wait_for(task,4)
                self.assertIsNone(other.poll())
                self.assertFalse(any(t.name=="atomloom-owned-service" for t in threading.enumerate()))
                if sys.platform.startswith("linux"):
                    # An orphan zombie may be briefly visible in some
                    # containers; it cannot execute or hold a descriptor.
                    def live(pid):
                        try:return Path(f"/proc/{pid}/stat").read_text().split(") ",1)[1].split()[0]!="Z"
                        except FileNotFoundError:return False
                    self.assertFalse(live(p));self.assertFalse(live(c))
                self.assertEqual(engine._slots._value,1)
            finally:
                if not task.done():
                    task.cancel()
                    try:await task
                    except asyncio.CancelledError:pass
                other.terminate();other.wait(timeout=3)


if __name__=="__main__":
    unittest.main()
