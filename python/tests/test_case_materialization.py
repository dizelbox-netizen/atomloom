"""Pinned native CLI fixture and malformed response checks for installed SDK."""
import asyncio
import hashlib
import json
import os
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

from atomloom import AsyncEngine, CaseMaterializationReceipt, Engine, EngineError


OK = {"schema":1,"status":"reproduced","case_count":3}
PINS = {
    "expect_plan": "e804232298970e747235930d64793083015979aa460e8bfc022b7ff754647c46",
    "expect_inputs": "3b6ec347e01fbf41c34083d2f7be37d7e9c8c5c7c3624a538706d6b0efdae93e",
    "expect_cases": "e3d3e3e549d3852b40a720d8a12ec48f0faeb5bae347c6a66585ef3f8a84546b",
}


class CaseMaterialization(unittest.TestCase):
    def test_closed_sync_and_async(self):
        expected = ["verify-case-materialization","--profile","v1","--materializer",str(Path("x").absolute()),PINS["expect_plan"],
                    "--inputs",str(Path("y").absolute()),PINS["expect_inputs"],"--cases",str(Path("z").absolute()),PINS["expect_cases"]]
        def invoke_sync(reply):
            with patch.object(Engine, "_call", return_value=reply) as call:
                try:
                    return Engine().verify_case_materialization("x","y","z",**PINS)
                finally:
                    call.assert_called_once_with(expected,strict_json=True)

        async def invoke_async(reply):
            with patch.object(AsyncEngine, "_local_command", return_value=reply) as call:
                try:
                    return await AsyncEngine().verify_case_materialization("x","y","z",**PINS)
                finally:
                    call.assert_awaited_once_with(expected,strict_json=True)

        for invoke in (invoke_sync, lambda r: asyncio.run(invoke_async(r))):
            self.assertEqual(invoke(OK), CaseMaterializationReceipt(1,"reproduced",3))
            for invalid in ({**OK,"schema":True}, {**OK,"case_count":True}, {**OK,"case_count":65},
                            {**OK,"case_count":0}, {**OK,"cases":["private"]}, {**OK,"status":"other"}):
                with self.assertRaisesRegex(EngineError,"invalid_engine_response"):
                    invoke(invalid)
        with patch.object(Engine, "_call",side_effect=EngineError("secret",stage="secret",node="secret")):
            with self.assertRaises(EngineError) as outcome:
                Engine().verify_case_materialization("x","y","z",**PINS)
            err = outcome.exception
            self.assertEqual((err.code,err.stage,err.node),("invalid_engine_response","",""))
            self.assertIsNone(err.__context__)

    @unittest.skipUnless(os.environ.get("ATOMLOOM_MATERIALIZATION_FIXTURE") and os.environ.get("ATOMLOOM_TEST_CLI"),"explicit synthetic native fixtures required")
    def test_native_installed(self):
        paths = tuple(Path(os.environ["ATOMLOOM_MATERIALIZATION_FIXTURE"])/n for n in
                      ("materialize.loom","equipment.json","expected-cases.json"))
        binary = os.environ["ATOMLOOM_TEST_CLI"]
        self.assertEqual(hashlib.sha256(paths[0].read_bytes()).hexdigest(),"d5129ee3b3f80ffa0f1ea49c71fcec6c2240e44e36295c641e45012b210bd6ce")
        sync = Engine(binary)
        async def native_async():
            return await AsyncEngine(binary).verify_case_materialization(*paths,**PINS)
        self.assertEqual(sync.verify_case_materialization(*paths,**PINS),CaseMaterializationReceipt(1,"reproduced",3))
        self.assertEqual(asyncio.run(native_async()),CaseMaterializationReceipt(1,"reproduced",3))
        for key in PINS:
            with self.assertRaisesRegex(EngineError,"conflict"):
                sync.verify_case_materialization(*paths,**{**PINS,key:"0"*64})
        with tempfile.TemporaryDirectory() as temp:
            changed = Path(temp)/"input.json"
            doc = json.loads(paths[1].read_bytes())
            doc["releases"][-1]["available"] = 16
            changed.write_text(json.dumps(doc))
            with self.assertRaisesRegex(EngineError,"conflict"):
                sync.verify_case_materialization(paths[0],changed,paths[2],
                    **{**PINS,"expect_inputs":hashlib.sha256(changed.read_bytes()).hexdigest()})
            # Real strict transport rejects duplicate keys before the receipt parser.
            fake = Path(temp)/"fake"
            fake.write_text("#!/bin/sh\nprintf '%s\\n' '{\"schema\":1,\"status\":\"reproduced\",\"case_count\":3,\"case_count\":4}'\n")
            fake.chmod(0o700)
            with self.assertRaisesRegex(EngineError,"invalid_engine_response"):
                Engine(fake).verify_case_materialization(*paths,**PINS)


if __name__ == "__main__":
    unittest.main()
