import asyncio
from hashlib import sha256
import json
import os
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory
import unittest

from atomloom import Engine, EngineError
from atomloom.async_engine import AsyncEngine

_OP = "local.workspace_entry@1.0.0"
_PINS = dict(expect_workspace="a"*64, expect_plan="b"*64, output="amount")
_FLAT = """loom 1; formula checked_route; input amount:int64;
output amount=$inputs.amount; output note="retained-literal";
"""
_SENTINEL = "PRIVATE_SAMPLE_NOT_A_FORMULA_LITERAL"


@unittest.skipUnless(os.name=="posix", "POSIX bounded synchronous collector")
class WorkspaceAppSDK(unittest.TestCase):
    def test_fake_process_closed_and_exact(self):
        with TemporaryDirectory() as work:
            root=Path(work)
            fake, target, payload, marker=(root/name for name in ("fake","workspace.json","payload","marker"))
            argv=["workspace-app",str(target),"--expect-workspace",_PINS["expect_workspace"],
                  "--expect-plan",_PINS["expect_plan"],"--output","amount"]
            fake.write_text("#!"+sys.executable+"\nimport sys\nfrom pathlib import Path\n"
             f"Path({str(marker)!r}).touch()\nassert sys.argv[1:] == {argv!r}\n"
             f"sys.stdout.buffer.write(Path({str(payload)!r}).read_bytes())\n",encoding="utf-8")
            fake.chmod(0o700)
            manifest={"schema":1,"name":"workspace-app","operations":{_OP:{"schema":1,"name":"checked_route",
                       "inputs":{"amount":"int64"},"steps":[],"outputs":{"amount":{"value":9223372036854775807}}}},
                      "routes":[{"method":"POST","path":"/api/run","use":_OP,"format":"json","output":"amount"}]}
            good=(json.dumps(manifest,separators=(",",":"))+"\n").encode()
            for client, is_async in ((Engine(fake),False),(AsyncEngine(fake,parallelism=1),True)):
                def call(path=target, **options):
                    result=client.build_workspace_app(path,**{**_PINS,**options})
                    return asyncio.run(result) if is_async else result
                marker.unlink(missing_ok=True)
                for path,options in [("-",{}),(target,{"bundle":1}),(target,{"output":"bad.port"}),
                                     (target,{"expect_plan":"A"*64})]:
                    with self.assertRaisesRegex(EngineError,"^AtomLoom: invalid_input$"):
                        call(path,**options)
                    self.assertFalse(marker.exists())
                payload.write_bytes(good)
                self.assertEqual(call(),good)
                for raw in (good[:-1],good+b"{}\n",good.replace(b'"schema":1',b'"schema":1,"schema":1',1),
                            good.replace(b'"/api/run"',b'"/api/other"'),good.replace(b'"POST"',b'"GET"'),
                            good.replace(b'"schema":1',b'"schema":true',1)):
                    payload.write_bytes(raw)
                    with self.assertRaisesRegex(EngineError,"^AtomLoom: invalid_engine_response$"):
                        call()
                payload.write_bytes(b"x"*((1<<20)+2))
                with self.assertRaisesRegex(EngineError,"^AtomLoom: output_limit$"):
                    call()

    @unittest.skipUnless(os.getenv("ATOMLOOM_WORKSPACE_APP_TEST_BIN") and os.getenv("ATOMLOOM_WORKSPACE_APP_TEST_BUNDLE"),
                         "requires exact compatible CLI and reviewed bundle fixture")
    def test_stock_manifest_cli_and_contract_parity_without_listener(self):
        binary=Path(os.environ["ATOMLOOM_WORKSPACE_APP_TEST_BIN"]).resolve()
        bundle=Path(os.environ["ATOMLOOM_WORKSPACE_APP_TEST_BUNDLE"]).read_text()
        engine,async_engine=Engine(binary),AsyncEngine(binary)
        with TemporaryDirectory() as work:
            root=Path(work)
            for is_bundle,source in ((False,_FLAT),(True,bundle)):
                target=root/"workspace.json"
                raw=json.dumps({"format":"atomloom.studio.workspace","version":1,
                                "formula":source,"inputs":json.dumps({"sample":_SENTINEL})}).encode()
                target.write_bytes(raw)
                plan=engine.compile_text(source)["plan_hash"]
                kw=dict(expect_workspace=sha256(raw).hexdigest(),expect_plan=plan,output="amount",bundle=is_bundle)
                expected=subprocess.run([binary,"workspace-app",target,"--expect-workspace",kw["expect_workspace"],
                      "--expect-plan",plan,"--output","amount",*(["--bundle"] if is_bundle else [])],
                      check=True,capture_output=True,stdin=subprocess.DEVNULL,timeout=10).stdout
                got=engine.build_workspace_app(target,**kw)
                self.assertEqual(got,expected)
                self.assertEqual(asyncio.run(async_engine.build_workspace_app(target,**kw)),expected)
                self.assertNotIn(_SENTINEL.encode(),got)
                self.assertEqual(list(root.iterdir()),[target])
                self.assertEqual(target.read_bytes(),raw)
                for replace in ({"expect_workspace":"0"*64},{"expect_plan":"0"*64}):
                    with self.assertRaisesRegex(EngineError,"^AtomLoom: conflict$"):
                        engine.build_workspace_app(target,**{**kw,**replace})
                app=root/"app.json"
                app.write_bytes(got)  # Only the test saves the manifest for compile-only inspection.
                contract=engine.app_contract(app)
                self.assertEqual(len(contract["routes"]),1)
                route=contract["routes"][0]
                self.assertEqual((route["method"],route["path"],route["plan_hash"]),("POST","/api/run",plan))
                self.assertEqual(route["output_schema"]["minimum"],-(1<<63))
                self.assertEqual(route["output_schema"]["maximum"],(1<<63)-1)
                app.unlink()


if __name__ == "__main__":
    unittest.main()
