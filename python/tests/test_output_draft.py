import asyncio
import json
import os
from pathlib import Path
from tempfile import TemporaryDirectory
import unittest
from unittest.mock import patch

from atomloom import AsyncEngine, Engine, EngineError, OutputDraft

FIXTURE = Path(__file__).resolve().parents[2] / "examples" / "caption-timing-summary"
SOURCE_PIN = "2c3449cd332bf3c72ead238392f30fe44a3462d111234c67db5cbf9ec31c8534"
PLAN_PIN = "025540c591b386f4354dc1423f8b735b5ee705d69d148137f090be2a2c3aff1d"
OPTIONS = dict(source_sha256=SOURCE_PIN, plan_sha256=PLAN_PIN,
               output="overlap_count", name="caption_overlap_only")
CLI_ARGS = ["output-draft", "--profile", "v1", "--source", str(FIXTURE / "flow.loom"), SOURCE_PIN,
            "--plan", PLAN_PIN, "--output", "overlap_count", "--name", "caption_overlap_only"]


def report(**changes):
    return dict(dict(schema=1, status="draft", source_sha256=SOURCE_PIN, source_plan_sha256=PLAN_PIN,
                     draft_plan_sha256="b"*64, output="overlap_count", retained_steps=3,
                     removed_steps=6, retained_inputs=2, removed_inputs=1,
                     formula="loom 1;\nformula caption_overlap_only;\noutput overlap_count = $steps.pick;\n"), **changes)


class OutputDraftWireTest(unittest.IsolatedAsyncioTestCase):
    async def test_exact_calls_validate_before_spawn_without_file_reads(self):
        sync, async_ = Engine("unused"), AsyncEngine("unused")
        path = FIXTURE/"flow.loom"
        with patch.object(Path, "open", side_effect=AssertionError("unexpected read")):
            with patch.object(sync,"_call",return_value=report()) as a, patch.object(async_,"_local_command",return_value=report()) as b:
                one = sync.derive_output_draft(path, **OPTIONS)
                two = await async_.derive_output_draft(path, **OPTIONS)
                a.assert_called_once_with(CLI_ARGS, strict_json=True)
                b.assert_awaited_once_with(CLI_ARGS, strict_json=True)
                self.assertIsInstance(one, OutputDraft)
                self.assertEqual(one, two)

        with patch.object(sync,"_call") as a, patch.object(async_,"_local_command") as b:
            for invalid_path in ("-","--option","bad\x00path",b"bytes","x"*4097,None):
                with self.assertRaisesRegex(EngineError,r"^AtomLoom: invalid_input$"):
                    sync.derive_output_draft(invalid_path, **OPTIONS)
                with self.assertRaisesRegex(EngineError,r"^AtomLoom: invalid_input$"):
                    await async_.derive_output_draft(invalid_path, **OPTIONS)
            for invalid_options in (dict(OPTIONS, name="space here"), dict(OPTIONS, output=""), dict(OPTIONS, plan_sha256="A"*64)):
                with self.assertRaisesRegex(EngineError,r"^AtomLoom: invalid_input$"):
                    sync.derive_output_draft(path, **invalid_options)
                with self.assertRaisesRegex(EngineError,r"^AtomLoom: invalid_input$"):
                    await async_.derive_output_draft(path, **invalid_options)
            a.assert_not_called()
            b.assert_not_awaited()

    async def test_closed_receipt_and_sanitized_failures(self):
        sync, async_ = Engine("unused"), AsyncEngine("unused")
        for bad in (report(schema=True),report(status="executed"),report(source_sha256="c"*64),
                    report(source_plan_sha256="c"*64),report(draft_plan_sha256=PLAN_PIN),
                    report(retained_steps=False),report(removed_steps=1022),report(removed_inputs=127),
                    report(formula=report()["formula"].replace("caption_overlap_only","other")),
                    report(formula=report()["formula"].replace("overlap_count","other")),
                    report(formula=report()["formula"].replace("output", "\ud800\noutput")),
                    report(unexpected="private-synthetic"),[]):
            with patch.object(sync,"_call",return_value=bad), patch.object(async_,"_local_command",return_value=bad):
                with self.assertRaisesRegex(EngineError,r"^AtomLoom: invalid_engine_response$"):
                    sync.derive_output_draft(FIXTURE/"flow.loom", **OPTIONS)
                with self.assertRaisesRegex(EngineError,r"^AtomLoom: invalid_engine_response$"):
                    await async_.derive_output_draft(FIXTURE/"flow.loom", **OPTIONS)

        for given, public in (("private-synthetic","engine_failed"),("conflict","conflict")):
            opaque = EngineError(given,stage="private-stage",node="private-node")
            with patch.object(sync,"_call",side_effect=opaque) as a, patch.object(async_,"_local_command",side_effect=opaque) as b:
                with self.assertRaisesRegex(EngineError,r"^AtomLoom: "+public+"$") as observed:
                    sync.derive_output_draft(FIXTURE/"flow.loom", **OPTIONS)
                self.assertEqual((observed.exception.stage,observed.exception.node,observed.exception.__context__),("","",None))
                with self.assertRaisesRegex(EngineError,r"^AtomLoom: "+public+"$"):
                    await async_.derive_output_draft(FIXTURE/"flow.loom", **OPTIONS)
                a.assert_called_once()
                b.assert_awaited_once()
        with patch.object(async_,"_local_command",side_effect=asyncio.CancelledError) as b:
            with self.assertRaises(asyncio.CancelledError):
                await async_.derive_output_draft(FIXTURE/"flow.loom", **OPTIONS)
            b.assert_awaited_once()


@unittest.skipUnless(os.environ.get("ATOMLOOM_TEST_BINARY"), "requires explicitly supplied trusted native CLI")
class OutputDraftInstalledTest(unittest.IsolatedAsyncioTestCase):
    async def test_installed_stock_caption_contract_and_exact_result(self):
        sync = Engine(os.environ["ATOMLOOM_TEST_BINARY"])
        async_ = AsyncEngine(os.environ["ATOMLOOM_TEST_BINARY"])
        src = FIXTURE/"flow.loom"
        with TemporaryDirectory(prefix="output-draft-sdk-test-") as temp:
            target = Path(temp)/"private-sentinel.loom"
            raw = src.read_bytes()
            target.write_bytes(raw)
            first = sync.derive_output_draft(target, **OPTIONS)
            self.assertEqual(first, await async_.derive_output_draft(target, **OPTIONS))
            self.assertEqual((first.retained_steps,first.removed_steps,first.retained_inputs,first.removed_inputs),(3,6,2,1))
            self.assertEqual(list(Path(temp).iterdir()),[target])
            self.assertEqual(target.read_bytes(),raw)
            self.assertNotIn("short_gap_ms",first.formula)
            target.write_bytes(raw+b"\n# private-sentinel\n")
            with self.assertRaisesRegex(EngineError,r"^AtomLoom: conflict$"):
                sync.derive_output_draft(target, **OPTIONS)
            with self.assertRaisesRegex(EngineError,r"^AtomLoom: conflict$"):
                await async_.derive_output_draft(src, **dict(OPTIONS, plan_sha256="0"*64))

        # These are deliberately independent caller actions after derivation.
        built = sync.compile_text(first.formula)
        self.assertEqual(built["plan_hash"],first.draft_plan_sha256)
        self.assertEqual(built["contract"]["input_schema"]["required"],["srt","witness_limit"])
        stock = json.loads((FIXTURE/"input.json").read_bytes())
        dense = "".join(f"{i}\n00:00:00,000 --> 00:00:01,000\nSynthetic cue\n\n" for i in range(1,513))
        for srt,expected in ((stock["srt"],4),(dense,130816)):
            bound = {"srt":srt,"witness_limit":2}
            self.assertEqual(sync.run(built["formula"],bound),{"overlap_count":expected})
            self.assertEqual(await async_.run(built["formula"],bound),{"overlap_count":expected})
