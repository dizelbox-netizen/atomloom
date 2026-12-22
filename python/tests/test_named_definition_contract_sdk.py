import asyncio
from dataclasses import FrozenInstanceError
from hashlib import sha256
import json
import os
from pathlib import Path
import sys
from tempfile import TemporaryDirectory
import unittest

from atomloom import Engine, EngineError, NamedDefinitionContract
from atomloom.async_engine import AsyncEngine

_OP = "local.select_bound@1.0.0"
_PINS = {"expect_bundle": "a"*64, "expect_entry_plan": "b"*64, "operation": _OP}


def _wire(report):
    return (json.dumps(report, separators=(",", ":"))+"\n").encode()


def _example_report():
    def schema(name, kind):
        return {"$schema":"https://json-schema.org/draft/2020-12/schema","type":"object",
                "required":[name],"additionalProperties":False,"properties":{name:kind}}
    return {"schema":1,"bundle_sha256":_PINS["expect_bundle"],"entry_plan_sha256":_PINS["expect_entry_plan"],
            "operation":_OP,"contract":{"contract_version":1,"formula":"named","plan_hash":"c"*64,
                "input_schema":schema("upper",{"type":"boolean"}),
                "output_schema":schema("out",{"type":"integer","minimum":-(1<<63),"maximum":(1<<63)-1})}}


@unittest.skipUnless(os.name=="posix", "POSIX synchronous pipe collector")
class NamedDefinitionContractSDK(unittest.TestCase):
    def test_bounded_and_closed_synthetic_process(self):
        with TemporaryDirectory() as directory:
            root = Path(directory)
            binary, expected_path, out, marker, stderr, exitfile = (
                root/name for name in ("fake-cli","bundle.loom","reply","started","stderr","exit")
            )
            expected = ["definition-contract","--profile","v1","--bundle",str(expected_path),
                        _PINS["expect_bundle"],"--entry-plan",_PINS["expect_entry_plan"],"--operation",_OP]
            binary.write_text("#!"+sys.executable+"\nfrom pathlib import Path\nimport os,sys\n"
                f"Path({str(marker)!r}).touch()\nassert sys.argv[1:] == {expected!r}\n"
                f"os.write(1,Path({str(out)!r}).read_bytes())\nos.write(2,Path({str(stderr)!r}).read_bytes())\n"
                f"sys.exit(int(Path({str(exitfile)!r}).read_bytes()))\n",encoding="utf-8")
            binary.chmod(0o700)
            obj = _example_report()
            good = _wire(obj)
            stderr.write_bytes(b"")
            exitfile.write_bytes(b"0")
            for client, is_async in ((Engine(binary),False),(AsyncEngine(binary,parallelism=1),True)):
                def call(path=expected_path, **opts):
                    result = client.definition_contract(path, **{**_PINS,**opts})
                    return asyncio.run(result) if is_async else result
                marker.unlink(missing_ok=True)
                for path, opts in [("-",{}),(expected_path,{"operation":"local.select_bound@01.0.0"}),
                                   (expected_path,{"expect_bundle":"A"*64})]:
                    with self.assertRaisesRegex(EngineError,"^AtomLoom: invalid_input$"):
                        call(path,**opts)
                    self.assertFalse(marker.exists())
                out.write_bytes(good)
                admitted = call()
                self.assertEqual(admitted.contract.output_schema["properties"]["out"]["maximum"], (1<<63)-1)
                with self.assertRaises(FrozenInstanceError):
                    admitted.schema=2
                with self.assertRaises(TypeError):
                    admitted.contract.output_schema["properties"]["out"]["maximum"]=0
                bad_kind = _example_report()
                bad_kind["contract"]["output_schema"]["properties"]["out"]["minimum"] = False
                leak = _example_report()
                leak["contract"]["input_schema"]["properties"]["upper"]["example"] = "PRIVATE"
                for raw in (good[:-1], good+b"{}\n", _wire(leak), _wire(bad_kind), _wire({**obj,"schema":True}),
                            _wire({**obj,"entry_plan_sha256":"f"*64}),
                            good.replace(b'"schema":1',b'"schema":1,"schema":1')):
                    out.write_bytes(raw)
                    with self.assertRaisesRegex(EngineError,"^AtomLoom: invalid_engine_response$"):
                        call()
                out.write_bytes(b"x"*((256<<10)+1))
                with self.assertRaisesRegex(EngineError,"^AtomLoom: output_limit$"):
                    call()
                out.write_bytes(good)
                stderr.write_bytes(b'{"code":"conflict","message":"PRIVATE"}\n')
                exitfile.write_bytes(b"1")
                with self.assertRaisesRegex(EngineError,"^AtomLoom: conflict$"):
                    call()
                stderr.write_bytes(b"")
                exitfile.write_bytes(b"0")

    @unittest.skipUnless(os.getenv("ATOMLOOM_NAMED_CONTRACT_TEST_BIN") and os.getenv("ATOMLOOM_NAMED_CONTRACT_TEST_FIXTURE"),
                         "set an exact stock CLI and the definition-draft example directory")
    def test_stock_contract_feeds_reviewed_detach_without_run(self):
        binary = Path(os.environ["ATOMLOOM_NAMED_CONTRACT_TEST_BIN"]).resolve()
        kit = Path(os.environ["ATOMLOOM_NAMED_CONTRACT_TEST_FIXTURE"]).resolve()
        bundle = kit/"bundle.loom"
        raw = bundle.read_bytes()
        engine = Engine(binary)
        entry = engine.compile_text(raw.decode())
        reviewed = engine.compile_text((kit/"reviewed-definition.loom").read_text())["contract"]
        pins = dict(expect_bundle=sha256(raw).hexdigest(),expect_entry_plan=entry["plan_hash"],operation=_OP)
        receipt = engine.definition_contract(bundle,**pins)
        self.assertIsInstance(receipt, NamedDefinitionContract)
        self.assertEqual(receipt,asyncio.run(AsyncEngine(binary).definition_contract(bundle,**pins)))
        self.assertEqual(receipt.contract.plan_hash,reviewed["plan_hash"])
        self.assertEqual(receipt.contract.input_schema["properties"]["upper"]["type"],"boolean")
        self.assertEqual(receipt.contract.output_schema["properties"]["result"]["type"],"object")
        self.assertNotIn("unrelated-fixture-marker",repr(receipt))
        self.assertFalse(hasattr(receipt,"source"))
        for replacement in ({"expect_bundle":"0"*64},{"expect_entry_plan":"0"*64}):
            with self.assertRaisesRegex(EngineError,"^AtomLoom: conflict$"):
                engine.definition_contract(bundle,**{**pins,**replacement})
        with self.assertRaisesRegex(EngineError,"^AtomLoom: invalid_input$"):
            engine.definition_contract(bundle,**{**pins,"operation":"object.get_int64@1.0.0"})
        detached = engine.derive_definition_draft(bundle,expect_source=pins["expect_bundle"],
                   expect_entry_plan=pins["expect_entry_plan"],operation=_OP,
                   expect_definition_plan=receipt.contract.plan_hash)
        self.assertEqual(detached.definition_plan_sha256,receipt.contract.plan_hash)
        self.assertEqual(bundle.read_bytes(),raw)


if __name__ == "__main__":
    unittest.main()
