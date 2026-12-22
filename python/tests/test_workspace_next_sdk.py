"""Strict receipt + real local CLI parity for the saved synthetic Workspace."""
import asyncio
import hashlib
import json
import os
import runpy
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest.mock import patch

from atomloom import AsyncEngine, Engine, EngineError
from atomloom._workspace_next import WORKSPACE_REPLY_LIMIT, workspace_next_artifact

def sha(raw):
    return hashlib.sha256(raw).hexdigest()

def artifact(**overrides):
    return json.dumps(dict(
        {"format":"atomloom.studio.workspace","version":1,"formula":"loom test","inputs":'{"min":-9223372036854775808}'},
        **overrides),separators=(",",":")).encode()+b"\n"

def options(path):
    return dict(result=path,expect_workspace="1"*64,expect_plan="2"*64,expect_result="3"*64,
                output="next",input="prior")

@unittest.skipUnless(os.name == "posix", "bounded local process")
class TestNextWorkspace(unittest.TestCase):
    def test_receipt_and_errors(self):
        raw=artifact()
        self.assertIs(workspace_next_artifact(raw),raw)
        for bad in (raw[:-1],raw+b"\n",raw.replace(b'"version":1',b'"version":true'),
                    raw.replace(b'"version":1',b'"version":1,"version":1'),artifact(inputs="[]"),
                    artifact(inputs='{"x":1,"x":2}'),artifact(inputs='{"x":1.0}'),
                    artifact(inputs='{"x":9223372036854775808}'),artifact(formula=" ")):
            with self.assertRaisesRegex(EngineError,"invalid_engine_response"):
                workspace_next_artifact(bad)

    def test_async_bounds_and_sanitization(self):
        async def run():
            engine=AsyncEngine("/unused/binary")
            with patch.object(engine,"_exchange",return_value=(1,artifact(),b'{"code":"conflict","message":"SENTINEL"}')) as exchange:
                with self.assertRaisesRegex(EngineError,"^AtomLoom: conflict$"):
                    await engine.build_next_workspace("in.json",**options("out.json"))
                self.assertEqual(exchange.call_args.kwargs,{"stdout_limit":WORKSPACE_REPLY_LIMIT})
            with patch.object(engine,"_exchange",return_value=(0,artifact(),b"SENTINEL")):
                with self.assertRaisesRegex(EngineError,"^AtomLoom: invalid_engine_response$"):
                    await engine.build_next_workspace("in.json",**options("out.json"))
        asyncio.run(run())

    def test_owned_child_reply_cap_and_error(self):
        with tempfile.TemporaryDirectory() as d:
            child=Path(d)/"stub"
            child.write_text("#!/bin/sh\nprintf '{\"code\":\"conflict\",\"message\":\"SENTINEL\"}\\n' >&2\nprintf 'SENTINEL'\nexit 1\n")
            child.chmod(0o700)
            for fn in (lambda:Engine(child).build_next_workspace("unused",**options("unused")),
                       lambda:asyncio.run(AsyncEngine(child).build_next_workspace("unused",**options("unused")))):
                with self.assertRaisesRegex(EngineError,"^AtomLoom: conflict$"):
                    fn()
            child.write_text("#!/bin/sh\nexec /bin/dd if=/dev/zero bs=1048576 count=5 2>/dev/null\n")
            for fn in (lambda:Engine(child).build_next_workspace("unused",**options("unused")),
                       lambda:asyncio.run(AsyncEngine(child).build_next_workspace("unused",**options("unused")))):
                with self.assertRaisesRegex(EngineError,"^AtomLoom: output_limit$"):
                    fn()

    def test_invalid_path_and_pin_before_spawn(self):
        sync = Engine("/unused")
        with patch("atomloom._workspace_next._local_path") as local, patch("atomloom._bounded_cli.read_process") as spawn:
            with self.assertRaisesRegex(EngineError, "^AtomLoom: invalid_input$"):
                sync.build_next_workspace("ignored", **dict(options("ignored"), expect_result="bad"))
            local.assert_not_called()
            with self.assertRaisesRegex(EngineError, "^AtomLoom: invalid_input$"):
                sync.build_next_workspace("-", **options("ignored"))
            spawn.assert_not_called()
        async def run():
            other = AsyncEngine("/unused")
            with patch.object(other, "_exchange") as spawn:
                for path, opts in (("ignored",dict(options("ignored"),expect_result="bad")),("-",options("ignored"))):
                    with self.assertRaisesRegex(EngineError, "^AtomLoom: invalid_input$"):
                        await other.build_next_workspace(path, **opts)
                spawn.assert_not_called()
        asyncio.run(run())

    def test_async_cancel_reaps_owned_child_and_releases_slot(self):
        async def run(root):
            shell = root / "stub"
            started = root / "pid"
            reply = root / "reply"
            reply.write_bytes(artifact())
            # Subprocess gets an intentionally small environment, so use
            # absolute paths and exec to keep the observed PID the owned child.
            shell.write_text(
                '#!/bin/sh\n'
                'if [ -f "$2" ]; then exec /bin/cat "$2"; fi\n'
                'printf "%s\n" "$$" > "$2"\n'
                'exec /bin/sleep 30\n'
            )
            shell.chmod(0o700)
            other = AsyncEngine(shell, timeout=12, parallelism=1)
            pending = asyncio.create_task(other.build_next_workspace(started, **options(reply)))
            try:
                for _ in range(400):
                    if started.exists() and started.read_text().strip():
                        break
                    if pending.done():
                        await pending
                    await asyncio.sleep(.01)
                else:
                    self.fail("owned child did not signal startup")
                pid = int(started.read_text())
                os.kill(pid, 0)
                pending.cancel()
                with self.assertRaises(asyncio.CancelledError):
                    await asyncio.wait_for(pending, 4)
                with self.assertRaises(ProcessLookupError):
                    os.kill(pid, 0)
                actual = await asyncio.wait_for(other.build_next_workspace(reply, **options(reply)), 4)
                self.assertEqual(actual, artifact())
            finally:
                if not pending.done():
                    pending.cancel()
                    await asyncio.gather(pending, return_exceptions=True)
        with tempfile.TemporaryDirectory() as tmp:
            asyncio.run(run(Path(tmp)))

    @unittest.skipUnless(os.environ.get("ATOMLOOM_NEXT_TEST_BIN") and os.environ.get("ATOMLOOM_NEXT_TEST_FIXTURE"),
                         "requires independently supplied stock CLI and public fixture")
    def test_exact_native_consumer(self):
        binary=os.environ["ATOMLOOM_NEXT_TEST_BIN"]
        example=Path(os.environ["ATOMLOOM_NEXT_TEST_FIXTURE"])
        flow=runpy.run_path(str(example/"check.py"))["FLOW"]
        oracle=json.loads((example/"oracle/fixtures.json").read_bytes())["A-B"]
        target={"previous":[],"observed":oracle["observed"],"excluded_id":9223372036854775807}
        def workspace(inputs):
            return json.dumps({"format":"atomloom.studio.workspace","version":1,
                               "formula":flow,"inputs":json.dumps(inputs)}).encode()
        fixture=workspace(target)
        with tempfile.TemporaryDirectory() as tmp:
            root=Path(tmp)
            path=root/"input.workspace.json";path.write_bytes(fixture)
            result=root/"result.json"
            def cli(*args):
                return subprocess.check_output([binary,*args],cwd=root,timeout=10)
            plan=json.loads(cli("check-workspace",path,"--expect-workspace",sha(fixture)))["plan_hash"]
            origin = root / "origin.workspace.json"
            origin.write_bytes(workspace({"previous": [], "observed": oracle["prior"], "excluded_id": 0}))
            raw = cli("run-workspace", origin, "--expect-plan", plan,
                      "--expect-workspace", sha(origin.read_bytes()))
            self.assertEqual(json.loads(raw), {"registry": oracle["prior"], "observed": oracle["prior"]})
            result.write_bytes(raw)
            args=dict(result=result,expect_workspace=sha(fixture),expect_plan=plan,expect_result=sha(raw),
                      output="registry",input="previous")
            original={p.name:p.read_bytes() for p in root.iterdir()}
            actual=cli("workspace-next",path,"--expect-workspace",sha(fixture),"--expect-plan",plan,
                       "--result",result,"--expect-result",sha(raw),"--output","registry","--input","previous")
            sync,other=Engine(binary),AsyncEngine(binary)
            self.assertEqual(sync.build_next_workspace(path,**args),actual)
            self.assertEqual(asyncio.run(other.build_next_workspace(path,**args)),actual)
            data=json.loads(actual)
            self.assertEqual(data["formula"],json.loads(fixture)["formula"])
            self.assertEqual(json.loads(data["inputs"]),dict(target,previous=oracle["prior"]))
            for altered in (dict(args,expect_result="0"*64),dict(args,expect_workspace="0"*64),
                            dict(args,expect_plan="0"*64,result=root/"absent")):
                with self.assertRaisesRegex(EngineError,"^AtomLoom: conflict$"):
                    sync.build_next_workspace(path,**altered)
                with self.assertRaisesRegex(EngineError,"^AtomLoom: conflict$"):
                    asyncio.run(other.build_next_workspace(path,**altered))
            self.assertEqual({p.name:p.read_bytes() for p in root.iterdir()},original)

if __name__=="__main__":
    unittest.main()
