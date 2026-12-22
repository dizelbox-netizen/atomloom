import asyncio
import json
import os
from pathlib import Path
from tempfile import TemporaryDirectory
import unittest
from unittest.mock import AsyncMock, patch

from atomloom import AsyncEngine, Engine, EngineError

ROOT = Path(os.getenv("ATOMLOOM_ARAZZO_FIXTURE",
                      str(Path(__file__).resolve().parents[2] / "examples" / "arazzo-pure-import")))
BINARY = os.getenv("ATOMLOOM_TEST_BINARY")
OPTS = {"source_alias": "./fixture.json", "workflow_id": "arithmetic"}
PIN = "a" * 64
FORMULA = {"schema":1, "name":"arithmetic", "inputs":{"a":"int64"},
           "steps":[{"id":"s","use":"integer.add@1.0.0",
                     "with":{"left":{"ref":"inputs.a"},"right":{"value":1}}}],
           "outputs":{"total":{"ref":"steps.s"}}}
REPORT = dict(status="import_review_only", workflow_id="arithmetic", plan_hash=PIN,
              arazzo_sha256=PIN, source_sha256=PIN, mapping_sha256=PIN, document=FORMULA)


class ArazzoSDKTest(unittest.TestCase):
    def test_route_args_and_closed_decoder(self):
        engine, async_engine = Engine(), AsyncEngine()
        with patch.object(engine, "_call", return_value=REPORT) as call:
            self.assertEqual(engine.import_arazzo("a", "o", "m", **OPTS), REPORT)
            args = call.call_args.args[0]
            self.assertEqual(args[0], "import-arazzo")
            self.assertEqual(args[4:], ["--source-alias", "./fixture.json", "--workflow", "arithmetic"])
            self.assertTrue(all(Path(x).is_absolute() for x in args[1:4]))
        bad_formula = {**FORMULA, "outputs":{"total":{"ref":"inputs.a"}}}
        for bad in (dict(REPORT, status="executed"), dict(REPORT, document=bad_formula),
                    dict(REPORT, source_sha256="garbage"), dict(REPORT, extra=True)):
            with patch.object(async_engine, "_local_command", AsyncMock(return_value=bad)):
                with self.assertRaisesRegex(EngineError, "invalid_engine_response"):
                    asyncio.run(async_engine.import_arazzo("a","o","m", **OPTS))
        workspace = {"format":"atomloom.studio.workspace","version":1,
                     "formula":json.dumps(FORMULA),"inputs":'{"a":9223372036854775807}'}
        with patch.object(async_engine, "_local_command", AsyncMock(return_value=workspace)) as call:
            async def export():
                return await async_engine.import_arazzo_workspace("a","o","m", **OPTS,
                                                                  expect_plan=PIN,sample="sample.json")
            self.assertEqual(asyncio.run(export()), workspace)
            self.assertEqual(call.call_args.args[0][-4:-1], ["--expect-plan",PIN,"--workspace-inputs"])
        for v in (dict(workspace, inputs='{"a":9223372036854775808}'),
                  dict(workspace, inputs='{"a":2,"a":3}'),dict(workspace,version=True)):
            with patch.object(engine,"_call",return_value=v):
                with self.assertRaisesRegex(EngineError,"invalid_engine_response"):
                    engine.import_arazzo_workspace("a","o","m", **OPTS,expect_plan=PIN,sample="sample.json")
        with patch.object(engine,"_call") as call:
            with self.assertRaisesRegex(EngineError,"invalid_input"):
                engine.import_arazzo("a","o","m",source_alias="https://example.invalid",workflow_id="arithmetic")
            call.assert_not_called()

    @unittest.skipUnless(BINARY and (ROOT/"workflow.json").is_file(), "native Arazzo fixture unavailable")
    def test_built_native_sync_async_and_exact_workspace(self):
        engine, aengine = Engine(BINARY), AsyncEngine(BINARY)
        docs = [ROOT / (name+".json") for name in ("workflow","source","mapping")]
        report = engine.import_arazzo(*docs, **OPTS)
        self.assertEqual(asyncio.run(aengine.import_arazzo(*docs, **OPTS)), report)
        with TemporaryDirectory() as temp:
            root = Path(temp)
            sample = root / "sample.json"
            original = '{\n "a":9223372036854775807\n}\n'
            sample.write_text(original)
            opts = dict(OPTS, expect_plan=report["plan_hash"], sample=sample)
            w = engine.import_arazzo_workspace(*docs, **opts)
            self.assertEqual(asyncio.run(aengine.import_arazzo_workspace(*docs, **opts)), w)
            self.assertEqual(w["inputs"], original)
            self.assertEqual(json.loads(w["formula"]), report["document"])
            self.assertEqual(sorted(x.name for x in root.iterdir()), ["sample.json"])
            with self.assertRaisesRegex(EngineError, "conflict"):
                engine.import_arazzo_workspace(*docs, **dict(opts, expect_plan="0"*64, sample=root/"missing.json"))
