import asyncio
from dataclasses import FrozenInstanceError
from hashlib import sha256
import json
import os
from pathlib import Path
import sys
import tempfile
import unittest

from atomloom import DefinitionDraft, Engine, EngineError
from atomloom.async_engine import AsyncEngine

_KEY = "local.select_bound@1.0.0"


def _receipt(formula, **pins):
    return dict(schema=1,status="draft",formula=formula,operation=pins["operation"],
                source_sha256=pins["expect_source"],entry_plan_sha256=pins["expect_entry_plan"],
                definition_plan_sha256=pins["expect_definition_plan"])


@unittest.skipUnless(os.name=="posix", "bounded synchronous collector requires POSIX")
class DefinitionDraftSDK(unittest.TestCase):
    @unittest.skipUnless(os.getenv("ATOMLOOM_DEFINITION_TEST_BIN") and os.getenv("ATOMLOOM_DEFINITION_TEST_FIXTURE"),
                         "requires stock definition-draft CLI and example")
    def test_installed_native_definition_and_fake_receipts(self):
        binary = Path(os.environ["ATOMLOOM_DEFINITION_TEST_BIN"]).resolve()
        kit = Path(os.environ["ATOMLOOM_DEFINITION_TEST_FIXTURE"]).resolve()
        source = kit/"bundle.loom"
        reviewed = (kit/"reviewed-definition.loom").read_text(encoding="utf-8")
        original = source.read_bytes()
        sync = Engine(binary)
        async_engine = AsyncEngine(binary, parallelism=1)
        pin_entry = sync.compile_text(original.decode("utf-8"))["plan_hash"]
        wanted = sync.compile_text(reviewed)
        pins = dict(expect_source=sha256(original).hexdigest(),expect_entry_plan=pin_entry,
                    operation=_KEY,expect_definition_plan=wanted["plan_hash"])
        draft = sync.derive_definition_draft(source, **pins)
        self.assertIsInstance(draft, DefinitionDraft)
        self.assertEqual(draft, asyncio.run(async_engine.derive_definition_draft(source, **pins)))
        self.assertEqual(sync.compile_text(draft.formula), wanted)
        self.assertEqual(set(wanted["formula"]["definitions"]), {"local.lower@1.0.0","local.upper@1.0.0"})
        self.assertIn("-9223372036854775808", draft.formula)
        self.assertIn("9223372036854775807", draft.formula)
        self.assertNotIn("unrelated-fixture-marker", draft.formula)
        self.assertEqual(source.read_bytes(),original)
        with self.assertRaises(FrozenInstanceError):
            draft.formula = ""
        for key in ("expect_source","expect_entry_plan","expect_definition_plan"):
            with self.assertRaisesRegex(EngineError,"^AtomLoom: conflict$"):
                sync.derive_definition_draft(source, **{**pins,key:"0"*64})
        with self.assertRaisesRegex(EngineError,"^AtomLoom: invalid_input$"):
            sync.derive_definition_draft(source, **{**pins,"operation":"local.missing@1.0.0"})

        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            child, out, marker = (root/name for name in ("fake-cli","reply","calls"))
            argv = ["definition-draft","--profile","v1","--source",str(source),pins["expect_source"],
                    "--entry-plan",pin_entry,"--operation",_KEY,"--definition-plan",wanted["plan_hash"]]
            child.write_text(
                "#!"+sys.executable+"\nimport os,sys,json\nfrom pathlib import Path\n"
                f"log=Path({str(marker)!r})\n"
                f"if sys.argv[1:] == {argv!r}:\n"
                "    with log.open('a') as f: f.write('detach\\n')\n"
                f"    sys.stdout.buffer.write(Path({str(out)!r}).read_bytes())\n"
                "elif sys.argv[1:] == ['invoke']:\n"
                "    with log.open('a') as f: f.write('compile\\n')\n"
                f"    os.execv({str(binary)!r},[{str(binary)!r},'invoke'])\n"
                "else: raise AssertionError('unexpected command')\n", encoding="utf-8",
            )
            child.chmod(0o700)
            good = (json.dumps(_receipt(draft.formula,**pins),separators=(",",":"))+"\n").encode()
            forged = (json.dumps(_receipt("loom 1;\nformula forged;\noutput value=42;\n",**pins))+"\n").encode()
            for client,is_async in ((Engine(child),False),(AsyncEngine(child,parallelism=1),True)):
                def invoke(path=source, **changes):
                    got = client.derive_definition_draft(path, **{**pins,**changes})
                    return asyncio.run(got) if is_async else got

                marker.unlink(missing_ok=True)
                for path,changes in [("-",{}),(source,{"operation":"local.select_bound@01.0.0"}),
                                     (source,{"expect_source":"A"*64})]:
                    with self.assertRaisesRegex(EngineError,"^AtomLoom: invalid_input$"):
                        invoke(path, **changes)
                self.assertFalse(marker.exists())
                for raw, code in ((good[:-1],"invalid_engine_response"),(good+b"{}\n","invalid_engine_response"),
                                  (good.replace(b'"schema":1',b'"schema":true'),"invalid_engine_response"),
                                  (good.replace(b'"schema":1',b'"schema":1,"schema":1'),"invalid_engine_response"),
                                  (good.replace(_KEY.encode(),b"local.other@1.0.0"),"invalid_engine_response"),
                                  (b"x"*((2<<20)+1),"output_limit")):
                    out.write_bytes(raw)
                    marker.unlink(missing_ok=True)
                    with self.assertRaisesRegex(EngineError,f"^AtomLoom: {code}$"):
                        invoke()
                    self.assertEqual(marker.read_text(),"detach\n")
                out.write_bytes(forged)
                marker.unlink()
                with self.assertRaisesRegex(EngineError,"^AtomLoom: invalid_engine_response$"):
                    invoke()
                self.assertEqual(marker.read_text(),"detach\ncompile\n")
                out.write_bytes(good)
                marker.unlink()
                self.assertEqual(invoke(),draft)
                self.assertEqual(marker.read_text(),"detach\ncompile\n")


if __name__=="__main__":
    unittest.main()
