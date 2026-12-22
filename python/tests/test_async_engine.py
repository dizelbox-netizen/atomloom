import asyncio
import hashlib
import json
import os
import sys
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

from atomloom import AsyncEngine, Engine, EngineError

ROOT = Path(__file__).resolve().parents[2]
BINARY = os.getenv("ATOMLOOM_TEST_BINARY")


class AsyncEngineTests(unittest.IsolatedAsyncioTestCase):
    def fake(self, body):
        home = tempfile.TemporaryDirectory()
        self.addCleanup(home.cleanup)
        p = Path(home.name) / "fake-engine"
        p.write_text(f"#!{sys.executable}\n" + body)
        p.chmod(0o700)
        return p

    @unittest.skipUnless(BINARY, "build binary and set ATOMLOOM_TEST_BINARY")
    async def test_real_cli_complete_and_rejected(self):
        base = ROOT / "examples" / "new-open-items"
        formula, inputs, expected = (
            json.loads((base / f"{n}.json").read_text()) for n in ("flow.loom", "input", "expected")
        )
        c = AsyncEngine(BINARY, parallelism=2)
        self.assertIn("run", (await c.capabilities())["operations"])
        self.assertTrue((await c.validate(formula, inputs))["inputs_checked"])
        self.assertIn("nodes", await c.explain(formula))
        runs = await asyncio.gather(*(c.run(formula, inputs) for _ in range(5)))
        self.assertTrue(all(outputs == expected for outputs in runs))
        with self.assertRaises(EngineError) as cm:
            await c.run(formula, {"invalid": True})
        self.assertEqual(cm.exception.code, "invalid_input")

    @unittest.skipUnless(BINARY, "build binary and set ATOMLOOM_TEST_BINARY")
    async def test_real_cli_ordered_packs_match_sync(self):
        base = ROOT / "examples" / "pinned-map"
        document = base / "flow.loom.json"
        formula = json.loads(document.read_text())
        inputs = json.loads((base / "input.json").read_text())
        expected = json.loads((base / "expected.json").read_text())
        paths = [base / "lookup.pack.json", base / "mapper.pack.json"]
        pins = tuple((p, hashlib.sha256(p.read_bytes()).hexdigest()) for p in paths)
        client = AsyncEngine(BINARY, parallelism=2)
        synchronous = Engine(BINARY)
        self.assertEqual(
            await client.validate(formula, inputs, pinned_packs=pins),
            synchronous.validate(document, inputs, pinned_packs=pins),
        )
        self.assertEqual(
            await client.explain(document, pinned_packs=pins),
            synchronous.explain(document, pinned_packs=pins),
        )
        runs = await asyncio.gather(*(client.run(formula, inputs, pinned_packs=pins) for _ in range(4)))
        self.assertEqual(runs, [expected] * 4)
        exact = runs[0]["checked"][0]["value"]["amount"]
        self.assertIs(type(exact), int)
        self.assertEqual(exact, 9223372036854775807)

        for rejected, code in (
            (pins[::-1], "invalid_version"),
            (((paths[0], "0" * 64), pins[1]), "conflict"),
            (((base / "missing.pack.json", pins[0][1]), pins[1]), "source_unavailable"),
        ):
            with self.subTest(rejected=rejected), self.assertRaises(EngineError) as cm:
                await client.run(document, inputs, pinned_packs=rejected)
            self.assertEqual(cm.exception.code, code)

    @unittest.skipUnless(BINARY, "build binary and set ATOMLOOM_TEST_BINARY")
    async def test_formula_contract_uses_native_schema_without_starting_a_run(self):
        formula = {
            "schema": 1, "name": "contract-overflow-probe", "inputs": {},
            "steps": [{"id": "add", "use": "integer.add@1.0.0",
                       "with": {"left": {"value": 9223372036854775807}, "right": {"value": 1}}}],
            "outputs": {"result": {"ref": "steps.add"}},
        }
        client = AsyncEngine(BINARY)
        sync = Engine(BINARY)
        self.assertIn("contract", (await client.capabilities())["operations"])
        contract = await client.contract(formula)
        self.assertEqual(contract, sync.contract(formula))
        self.assertEqual(contract["input_schema"]["required"], [])
        self.assertEqual(contract["output_schema"]["properties"]["result"]["maximum"], 9223372036854775807)
        self.assertEqual(contract["plan_hash"], (await client.validate(formula))["plan_hash"])
        with self.assertRaises(EngineError) as cm:
            await client.run(formula, {})
        self.assertEqual(cm.exception.code, "invalid_input")

    async def test_formula_contract_rejects_inconsistent_and_extra_fields(self):
        async def check(field):
            client = AsyncEngine(self.fake(
                "import json,sys\n"
                "r=json.load(sys.stdin)\n"
                "contract={'contract_version':1,'formula':'typed','plan_hash':'a'*64}\n"
                "shape={'$schema':'https://json-schema.org/draft/2020-12/schema','type':'object','required':['out'],"
                "'additionalProperties':False,'properties':{'out':{'type':'boolean'}}}\n"
                "contract.update(input_schema=shape,output_schema=shape)\n"
                "response={'protocol':1,'state':'completed','request_id':r['request_id'],'plan_hash':'a'*64,'contract':contract}\n"
                f"{field}\n"
                "print(json.dumps(response))\n"
            ))
            with self.assertRaises(EngineError) as cm:
                await client.contract({})
            self.assertEqual(cm.exception.code, "invalid_engine_response")

        await check("response['plan_hash']='b'*64")
        await check("contract['output_schema']['properties']['out']['default']=True")
        await check("response['outputs']={}")
        await check("contract['contract_version']=True")

    async def test_pin_validation_and_workspace_cleanup(self):
        client = AsyncEngine()
        pins = [(Path("--pack with spaces.json"), "0" * 64)]
        workspaces = []

        async def exchange(args, work):
            workspaces.append(Path(work))
            self.assertEqual(args[0], "run")
            self.assertEqual(args[-3:], ["--pack", str(pins[0][0].absolute()), pins[0][1]])
            self.assertEqual(json.loads(Path(args[1]).read_bytes()), {"name": "Проверка"})
            self.assertEqual(json.loads(Path(args[3]).read_bytes()), {"count": 2})
            return 0, b'{"answer":2}', b""

        with patch.object(client, "_exchange", side_effect=exchange) as call:
            self.assertEqual(
                await client.run({"name": "Проверка"}, {"count": 2}, pinned_packs=pins),
                {"answer": 2},
            )
            self.assertFalse(workspaces[0].exists())
            for invalid, code in (([("p", "A" * 64)], "invalid_input"), (pins * 33, "limit")):
                with self.subTest(invalid=invalid), self.assertRaises(EngineError) as cm:
                    await client.run({}, {}, pinned_packs=invalid)
                self.assertEqual(cm.exception.code, code)
            with self.assertRaises(EngineError) as cm:
                await client.explain({}, {}, pinned_packs=pins)
            self.assertEqual(cm.exception.code, "invalid_input")
            self.assertEqual(call.await_count, 1)

    async def test_cancel_when_queue_slot_is_granted_does_not_invoke(self):
        queued = asyncio.Event()

        class ObservedSlot(asyncio.Semaphore):
            async def acquire(self):
                if self.locked():
                    queued.set()
                return await super().acquire()

        engine = AsyncEngine(parallelism=1, queue_timeout=.1)
        engine._slots = ObservedSlot(1)
        await engine._slots.acquire()
        with patch.object(engine, "_exchange") as exchange:
            task = asyncio.create_task(engine.capabilities())
            await asyncio.wait_for(queued.wait(), 1)
            engine._slots.release()
            # Wake the acquire task first, then cancel its caller in this
            # loop turn, before the caller resumes from the completed wait.
            asyncio.get_running_loop().call_soon(task.cancel)
            with self.assertRaises(asyncio.CancelledError):
                await task
            exchange.assert_not_called()

        # The completed acquisition was returned exactly once.
        await engine._acquire()
        self.assertTrue(engine._slots.locked())
        engine._slots.release()

    async def test_queue_timeout_does_not_invoke_or_reduce_capacity(self):
        engine = AsyncEngine(parallelism=1, queue_timeout=.03)
        await engine._slots.acquire()
        try:
            with patch.object(engine, "_exchange") as exchange:
                with self.assertRaises(EngineError) as cm:
                    await engine.run({}, {}, pinned_packs=[("reviewed.json", "0" * 64)])
                self.assertEqual(cm.exception.code, "queue_deadline")
                exchange.assert_not_called()
        finally:
            engine._slots.release()
        await engine._acquire()
        self.assertTrue(engine._slots.locked())
        engine._slots.release()

    async def test_wrong_identity_and_duplicate_keys(self):
        for response, code in (
            ('{"protocol":1,"request_id":"wrong","state":"completed"}', "request_mismatch"),
            ('{"protocol":1,"protocol":2,"request_id":"wrong","state":"completed"}', "invalid_engine_response"),
        ):
            target = self.fake(f"import sys\nsys.stdin.buffer.read()\nprint({response!r})\n")
            with self.assertRaises(EngineError) as cm:
                await AsyncEngine(target).capabilities()
            self.assertEqual(cm.exception.code, code)

    async def test_stderr_ceiling(self):
        target = self.fake("import sys,time\nsys.stdin.buffer.read()\nsys.stderr.write('a'*1000000)\ntime.sleep(30)\n")
        with self.assertRaises(EngineError) as cm:
            await AsyncEngine(target, timeout=3).capabilities()
        self.assertEqual(cm.exception.code, "output_limit")

    async def test_cancel_and_timeout_reap_child(self):
        real_spawn = asyncio.create_subprocess_exec
        for via_cancel in (True, False):
            with self.subTest(via_cancel=via_cancel):
                executable = self.fake("import time\ntime.sleep(30)\n")
                engine = AsyncEngine(executable, timeout=5 if via_cancel else 1)
                operation = (
                    engine.run({}, {}, pinned_packs=[("reviewed.json", "0" * 64)])
                    if via_cancel else engine.capabilities()
                )
                started = asyncio.get_running_loop().create_future()

                async def observe_spawn(*args, **kwargs):
                    proc = await real_spawn(*args, **kwargs)
                    started.set_result(proc)
                    return proc

                # Observe the real subprocess as soon as the transport opens.
                # Do not depend on the child interpreter starting or writing a file.
                with patch.object(asyncio, "create_subprocess_exec", new=observe_spawn):
                    handle = asyncio.create_task(operation)
                    try:
                        done, _ = await asyncio.wait((started, handle), timeout=5,
                                                     return_when=asyncio.FIRST_COMPLETED)
                        if started not in done:
                            if handle in done:
                                await handle
                            self.fail("real child subprocess did not start")
                        proc = started.result()
                        if via_cancel:
                            handle.cancel()
                            with self.assertRaises(asyncio.CancelledError):
                                await handle
                        else:
                            with self.assertRaises(EngineError) as cm:
                                await handle
                            self.assertEqual(cm.exception.code, "deadline")
                        self.assertIsNotNone(proc.returncode)
                        with self.assertRaises(ProcessLookupError):
                            os.kill(proc.pid, 0)
                    finally:
                        if not handle.done():
                            handle.cancel()
                        await asyncio.gather(handle, return_exceptions=True)
