import asyncio
from dataclasses import FrozenInstanceError
from hashlib import sha256
import json
import os
from pathlib import Path
import sys
from tempfile import TemporaryDirectory
import unittest

from atomloom import Engine, EngineError, ImportedDefinitionDraft
from atomloom.async_engine import AsyncEngine


@unittest.skipUnless(
    os.name == "posix" and os.getenv("ATOMLOOM_IMPORT_TEST_BIN") and os.getenv("ATOMLOOM_IMPORT_TEST_EXAMPLES"),
    "requires POSIX and explicit existing stock CLI + example directories",
)
class DefinitionImportSDK(unittest.TestCase):
    def test_flat_nested_and_forged_import(self):
        binary = Path(os.environ["ATOMLOOM_IMPORT_TEST_BIN"]).resolve()
        examples = Path(os.environ["ATOMLOOM_IMPORT_TEST_EXAMPLES"]).resolve()
        engine, async_engine = Engine(binary), AsyncEngine(binary, parallelism=1)
        for profile, directory in (("v1", "definition-import"), ("v2", "nested-definition-import")):
            with self.subTest(profile=profile):
                target, child = (examples/directory/name for name in ("target.loom", "definition.loom"))
                target_raw, child_raw = target.read_bytes(), child.read_bytes()
                before, source = [engine.compile_text(raw.decode()) for raw in (target_raw, child_raw)]
                kwargs = dict(profile=profile, operation="local.capacity@2.0.0",
                              expect_bundle=sha256(target_raw).hexdigest(), expect_source=sha256(child_raw).hexdigest(),
                              expect_entry_plan=before["plan_hash"], expect_definition_plan=source["plan_hash"])
                result = engine.import_definition_draft(target, child, **kwargs)
                self.assertIsInstance(result, ImportedDefinitionDraft)
                self.assertEqual(result, asyncio.run(async_engine.import_definition_draft(target, child, **kwargs)))
                self.assertTrue(result.formula.encode().startswith(target_raw))
                self.assertEqual(engine.compile_text(result.formula)["plan_hash"], before["plan_hash"])
                if profile == "v2":
                    self.assertIn("-9223372036854775808", result.formula)
                    self.assertIn("9223372036854775807", result.formula)
                with self.assertRaises(FrozenInstanceError):
                    result.formula = ""
                for field in ("expect_bundle", "expect_source", "expect_entry_plan", "expect_definition_plan"):
                    with self.assertRaisesRegex(EngineError, "^AtomLoom: conflict$"):
                        engine.import_definition_draft(target, child, **{**kwargs, field:"0"*64})
                self.assertEqual((target.read_bytes(), child.read_bytes()), (target_raw, child_raw))
                if profile == "v1":
                    continue
                with TemporaryDirectory() as temporary:
                    root=Path(temporary)
                    fake, reply, marker=(root/name for name in ("fake","reply","calls"))
                    fake.write_text("#!"+sys.executable+"\nfrom pathlib import Path\nimport os,sys\n"
                        f"log=Path({str(marker)!r})\nwith log.open('a') as f: f.write(sys.argv[1]+'\\n')\n"
                        "if sys.argv[1] == 'definition-import':\n"
                        f"    assert sys.argv[3] == {profile!r}\n"
                        f"    sys.stdout.buffer.write(Path({str(reply)!r}).read_bytes())\n"
                        "elif sys.argv[1:] == ['invoke']:\n"
                        f"    os.execv({str(binary)!r},[{str(binary)!r},'invoke'])\n"
                        "else: raise AssertionError('unexpected mode')\n",encoding="utf-8")
                    fake.chmod(0o700)
                    local=Engine(fake)
                    def wire(fields):
                        return (json.dumps(fields,separators=(",",":"))+"\n").encode()
                    fields=vars(result).copy()
                    for args, values in [((target,child),{**kwargs,"profile":"v3"}),
                                         ((target,"-"),kwargs),((target,child),{**kwargs,"expect_source":"A"*64})]:
                        with self.assertRaisesRegex(EngineError,"^AtomLoom: invalid_input$"):
                            local.import_definition_draft(*args, **values)
                        self.assertFalse(marker.exists())
                    for bad in (wire({**fields,"schema":True}),wire(fields)[:-1],
                                wire(fields).replace(b'"schema":1',b'"schema":1,"schema":1'),
                                wire({**fields,"operation":"local.wrong@2.0.0"})):
                        marker.unlink(missing_ok=True)
                        reply.write_bytes(bad)
                        with self.assertRaisesRegex(EngineError,"^AtomLoom: invalid_engine_response$"):
                            local.import_definition_draft(target,child,**kwargs)
                        self.assertEqual(marker.read_text(),"definition-import\n")
                    # Keep all receipt keys and the complete destination prefix,
                    # but add an unrelated declaration to the forged response.
                    reply.write_bytes(wire({**fields,"formula":result.formula+
                                            '\ndef local.forged@1.0.0 { loom 1; formula forged; output x=1; }\n'}))
                    marker.unlink()
                    with self.assertRaisesRegex(EngineError,"^AtomLoom: invalid_engine_response$"):
                        local.import_definition_draft(target,child,**kwargs)
                    self.assertEqual(marker.read_text(),"definition-import\ninvoke\ninvoke\ninvoke\n")
                    reply.write_bytes(wire(fields))
                    marker.unlink()
                    self.assertEqual(local.import_definition_draft(target,child,**kwargs),result)
                    self.assertEqual(marker.read_text(),"definition-import\ninvoke\ninvoke\ninvoke\ninvoke\n")


if __name__=="__main__":
    unittest.main()
