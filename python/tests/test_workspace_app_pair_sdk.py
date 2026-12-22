import asyncio
from dataclasses import replace
from hashlib import sha256
import json
import os
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory
import unittest

from atomloom import Engine, EngineError, WorkspaceAppMethod
from atomloom.async_engine import AsyncEngine

_NAME = "reviewed"
_AMOUNT = "loom 1; formula quantity; input amount:int64; output number=$inputs.amount; output note=\"literal\";"
_LABEL = "loom 1; formula naming; input text:string; output label=$inputs.text;"
_SENTINELS = ("do-not-embed-first-sample", "do-not-embed-second-sample")


def _expected(method):
    return ("--method",method.name,str(method.workspace),method.expect_workspace,method.expect_plan,method.output)


def _wire(methods):
    options = sorted(methods,key=lambda m:m.name)
    routes, operations = [], {}
    for method in options:
        key="local.workspace_"+method.name+"@1.0.0"
        routes.append(dict(method="POST",path="/api/v1/"+method.name,use=key,format="json",output=method.output))
        operations[key]=dict(schema=1,name=method.name,inputs={},steps=[],
                             outputs={method.output:{"value":9223372036854775807}})
    return dict(schema=1,name=_NAME,operations=operations,routes=routes)


@unittest.skipUnless(os.name=="posix", "POSIX pipe collector for the synchronous method")
class WorkspaceAppPairSDK(unittest.TestCase):
    def test_synthetic_subprocess_closed_and_exact(self):
        with TemporaryDirectory() as temp:
            root=Path(temp)
            fake, payload, marker, errfile, exitfile=(root/n for n in ("fake","reply","marker","stderr","exit"))
            first=WorkspaceAppMethod("number",root/"number.json","a"*64,"b"*64,"number")
            second=WorkspaceAppMethod("label",root/"label.json","c"*64,"d"*64,"label")
            args=["workspace-app-pair",_NAME,*_expected(first),*_expected(second)]
            fake.write_text("#!"+sys.executable+"\nimport os,sys\nfrom pathlib import Path\n"
                f"Path({str(marker)!r}).touch()\nassert sys.argv[1:] == {args!r}\n"
                f"os.write(1,Path({str(payload)!r}).read_bytes())\n"
                f"os.write(2,Path({str(errfile)!r}).read_bytes())\n"
                f"sys.exit(int(Path({str(exitfile)!r}).read_bytes()))\n",encoding="utf-8")
            fake.chmod(0o700)
            def wire(obj):
                return (json.dumps(obj,separators=(",",":"))+"\n").encode()
            good=wire(_wire((first,second)))
            for client,is_async in ((Engine(fake),False),(AsyncEngine(fake,parallelism=1),True)):
                def call(name=_NAME,a=first,b=second):
                    result=client.build_workspace_app_pair(name,a,b)
                    return asyncio.run(result) if is_async else result
                errfile.write_bytes(b"");exitfile.write_bytes(b"0")
                marker.unlink(missing_ok=True)
                for name,a,b,code in [
                    (_NAME,first,replace(second,name=first.name),"conflict"),
                    ("bad-name",first,second,"invalid_input"),
                    (_NAME,replace(first,workspace="-"),second,"invalid_input"),
                    (_NAME,first,replace(second,expect_plan="A"*64),"invalid_input"),
                ]:
                    with self.assertRaisesRegex(EngineError,f"^AtomLoom: {code}$"):
                        call(name,a,b)
                    self.assertFalse(marker.exists())
                payload.write_bytes(good)
                self.assertEqual(call(),good)
                swapped=_wire((first,second));swapped["routes"].reverse()
                for raw in (good[:-1],good+b"{}\n",good.replace(b'"schema":1',b'"schema":1,"schema":1',1),
                            good.replace(b'"schema":1',b'"schema":true',1),wire(swapped),
                            good.replace(b'"/api/v1/label"',b'"/api/v1/extra"'),
                            good.replace(b'"output":"label"',b'"output":"number"')):
                    payload.write_bytes(raw)
                    with self.assertRaisesRegex(EngineError,"^AtomLoom: invalid_engine_response$"):
                        call()
                payload.write_bytes(b"x"*((1<<20)+2))
                with self.assertRaisesRegex(EngineError,"^AtomLoom: output_limit$"):
                    call()
                payload.write_bytes(good)
                errfile.write_bytes(b'{"code":"conflict","message":"PRIVATE"}\n');exitfile.write_bytes(b"1")
                with self.assertRaisesRegex(EngineError,"^AtomLoom: conflict$"):
                    call()

    @unittest.skipUnless(os.getenv("ATOMLOOM_WORKSPACE_PAIR_TEST_BIN"),"requires exact compatible stock CLI")
    def test_actual_pair_matches_cli_and_typed_contract(self):
        binary=Path(os.environ["ATOMLOOM_WORKSPACE_PAIR_TEST_BIN"]).resolve()
        engine, async_engine=Engine(binary),AsyncEngine(binary)
        with TemporaryDirectory() as work:
            root=Path(work)
            def stage(name, source, output, sentinel):
                plan=engine.compile_text(source)
                document=source if name=="number" else json.dumps(plan["formula"])
                path=root/(name+".json")
                raw=json.dumps(dict(format="atomloom.studio.workspace",version=1,formula=document,
                                    inputs=json.dumps({"sample":sentinel}))).encode()
                path.write_bytes(raw)
                return WorkspaceAppMethod(name,path,sha256(raw).hexdigest(),plan["plan_hash"],output)
            left,right=(stage("number",_AMOUNT,"number",_SENTINELS[0]),
                        stage("label",_LABEL,"label",_SENTINELS[1]))
            copied={method.workspace:method.workspace.read_bytes() for method in (left,right)}
            expected=subprocess.run([binary,"workspace-app-pair",_NAME,*_expected(left),*_expected(right)],
                                    check=True,capture_output=True,stdin=subprocess.DEVNULL,timeout=10).stdout
            actual=engine.build_workspace_app_pair(_NAME,left,right)
            self.assertEqual(actual,expected)
            self.assertEqual(asyncio.run(async_engine.build_workspace_app_pair(_NAME,right,left)),expected)
            self.assertTrue(all(s.encode() not in actual for s in _SENTINELS))
            self.assertEqual(set(root.iterdir()),set(copied))
            for method in (left,right):
                altered=replace(method,expect_workspace="0"*64)
                a,b=(altered,right) if method==left else (left,altered)
                with self.assertRaisesRegex(EngineError,"^AtomLoom: conflict$"):
                    engine.build_workspace_app_pair(_NAME,a,b)
                altered=replace(method,expect_plan="0"*64)
                a,b=(altered,right) if method==left else (left,altered)
                with self.assertRaisesRegex(EngineError,"^AtomLoom: conflict$"):
                    engine.build_workspace_app_pair(_NAME,a,b)
            with self.assertRaisesRegex(EngineError,"^AtomLoom: invalid_input$"):
                engine.build_workspace_app_pair(_NAME,left,replace(right,output="unknown"))
            self.assertTrue(all(path.read_bytes()==raw for path,raw in copied.items()))
            app=root/"app.json"
            app.write_bytes(actual)  # Only this test writes the artifact for compile-only inspection.
            contract=engine.app_contract(app)
            label,number=contract["routes"]
            self.assertEqual((label["path"],label["plan_hash"],label["output_schema"]["type"]),
                             ("/api/v1/label",right.expect_plan,"string"))
            self.assertEqual((number["path"],number["plan_hash"],number["output_schema"]["minimum"],
                              number["output_schema"]["maximum"]),
                             ("/api/v1/number",left.expect_plan,-(1<<63),(1<<63)-1))


if __name__=="__main__":
    unittest.main()
