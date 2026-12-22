import asyncio
import copy
import json
import os
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

from atomloom import AsyncEngine, Engine, EngineError


BINARY = os.getenv("ATOMLOOM_TEST_BINARY")
ROOT = Path(__file__).resolve().parents[2] / "examples" / "browser-action"


def load(name):
    return json.loads((ROOT / (name + ".json")).read_bytes())


class BrowserReplayTest(unittest.TestCase):
    @unittest.skipUnless(BINARY, "build the CLI and set ATOMLOOM_TEST_BINARY")
    def test_api_confirmation_both_transports(self):
        doc, inputs, replies = load("api-formula"), load("api-input"), load("api-replay")
        engine = Engine(BINARY)
        plan = engine.plan_browser(doc, inputs)
        self.assertEqual(plan["verification_step"], "after_ok")
        self.assertEqual([a["op"] for a in plan["actions"]], ["open", "get", "button", "click", "get"])
        pin = plan["scope_sha256"]
        result = engine.replay_browser(doc, inputs, replies=replies, expect_scope=pin)
        self.assertEqual(result["outputs"], {"delivery": "simulated", "verified": True})
        refused = dict(replies, after=replies["before"])
        denied = engine.replay_browser(doc, inputs, replies=refused, expect_scope=pin)
        self.assertEqual(denied["outputs"], {"delivery": "simulated", "verified": False})
        for patch_ in ({"before": False}, {"after": {}}, {"ready": "false"},
                       {"before": "x" * ((1 << 20) + 1)}, {"extra": True}):
            with self.assertRaises(EngineError) as exc:
                engine.replay_browser(doc, inputs, replies=dict(replies, **patch_))
            self.assertEqual(exc.exception.code, "invalid_input")
        for patch_ in ({"verification_step": "ready"}, {"actions": plan["actions"][:-1]}):
            with patch.object(engine, "_call", return_value=dict(plan, **patch_)), self.assertRaises(EngineError):
                engine.plan_browser(doc, inputs)
        with patch.object(engine, "_call", side_effect=[plan, dict(denied, outputs=result["outputs"])]), self.assertRaises(EngineError):
            engine.replay_browser(doc, inputs, replies=refused)

        async def run():
            client = AsyncEngine(BINARY)
            self.assertEqual(await client.plan_browser(ROOT / "api-formula.json", ROOT / "api-input.json"), plan)
            self.assertEqual(await client.replay_browser(doc, inputs, replies=refused, expect_scope=pin), denied)
        asyncio.run(run())

    def test_options_never_enable_a_driver(self):
        engine = Engine()
        with patch.object(engine, "_call") as run:
            for replies in (None, {}, {"ready": 1}, {"check": "Yes"}, {"k": {}}, {"a": True, "b": 0}):
                with self.assertRaises(EngineError):
                    engine.replay_browser(load("formula"), load("input"), replies=replies)
            with self.assertRaises(EngineError):
                engine.replay_browser(load("formula"), load("input"), replies=load("replay"), expect_scope="wrong")
            with self.assertRaises(TypeError):
                engine.replay_browser(load("formula"), load("input"), replies=load("replay"), driver="program")
            run.assert_not_called()

    def test_bad_plan_discloses_no_child_diagnostics(self):
        engine = Engine()
        with patch.object(engine, "_call", return_value={"private": True}) as call, self.assertRaises(EngineError) as exc:
            engine.replay_browser(load("formula"), load("input"), replies=load("replay"))
        self.assertEqual(exc.exception.code, "invalid_engine_response")
        self.assertEqual(call.call_count, 1)
        self.assertNotIn("private", str(exc.exception))
        self.assertFalse(Path(call.call_args.args[0][1]).parent.exists())

    @unittest.skipUnless(BINARY, "build the CLI and set ATOMLOOM_TEST_BINARY")
    def test_exact_plan_both_transports_and_changed_inputs(self):
        engine = Engine(BINARY)
        doc, inputs = load("formula"), load("input")
        plan = engine.plan_browser(doc, inputs)
        self.assertEqual([a["step"] for a in plan["actions"]], ["page", "ready", "submit", "check"])
        self.assertEqual(plan["actions"][2]["text"], inputs["label"])
        self.assertEqual(plan["actions"][2]["selector"], "#finish")
        pin = plan["scope_sha256"]
        for ready in (False, True):
            for verified in (False, True):
                r = engine.replay_browser(doc, inputs, replies=dict(ready=ready, check=verified), expect_scope=pin)
                self.assertEqual(r["scope_sha256"], pin)
                self.assertEqual(r["plan_sha256"], plan["plan"]["hash"])
                self.assertEqual(r["mode"], "replay")
                self.assertEqual(r["outputs"], dict(verified=verified, delivery="simulated" if ready else "skipped"))
        with self.assertRaises(EngineError) as exc:
            engine.replay_browser(doc, dict(inputs, label="A & <B>"), replies=load("replay"), expect_scope=pin)
        self.assertEqual(exc.exception.code, "conflict")
        for bad in ({"ready": True}, dict(load("replay"), extra=False)):
            with self.assertRaises(EngineError) as exc:
                engine.replay_browser(doc, inputs, replies=bad)
            self.assertEqual(exc.exception.code, "invalid_input")

        async def run():
            client = AsyncEngine(BINARY)
            self.assertEqual(await client.plan_browser(ROOT / "formula.json", ROOT / "input.json"), plan)
            self.assertEqual(await client.replay_browser(doc, inputs, replies=ROOT / "replay.json", expect_scope=pin), r)
        asyncio.run(run())

    @unittest.skipUnless(BINARY, "build the CLI and set ATOMLOOM_TEST_BINARY")
    def test_plan_and_receipt_must_match_snapshot(self):
        engine = Engine(BINARY)
        doc, inputs, replies = load("formula"), load("input"), load("replay")
        plan = engine.plan_browser(doc, inputs)
        r = engine.replay_browser(doc, inputs, replies=replies)
        for patch_ in ({"selector": "#other"}, {"text": "Other"}, {"url": "https://example.invalid/"}, {"op": "matches"}):
            p = copy.deepcopy(plan)
            p["actions"][1].update(patch_)
            with patch.object(engine, "_call", return_value=p) as call, self.assertRaises(EngineError) as exc:
                engine.replay_browser(doc, inputs, replies=replies)
            self.assertEqual(call.call_count, 1)
            self.assertEqual(exc.exception.code, "invalid_engine_response")
        for bad in (None, {}, dict(r, checks={}), dict(r, checks={"ready": False, "check": True}),
                    dict(r, checks={"ready": 1, "check": True}), dict(r, delivery="attempted"), dict(r, mode="live"), dict(r, steps=r["steps"][::-1]),
                    dict(r, plan_sha256="d" * 64), dict(r, scope_sha256="e" * 64), dict(r, recheck=True),
                    dict(r, outputs=dict(r["outputs"], verified=1)), dict(r, outputs=dict(r["outputs"], verified=False)),
                    dict(r, outputs=dict(r["outputs"], delivery="skipped"))):
            with patch.object(engine, "_call", side_effect=[plan, bad]) as call, self.assertRaises(EngineError) as exc:
                engine.replay_browser(doc, inputs, replies=replies)
            self.assertEqual(exc.exception.code, "invalid_engine_response")
            first, last = (entry.args[0] for entry in call.call_args_list)
            self.assertEqual(first[::2], ["browser-plan", "--input"])
            self.assertEqual(last[::2], ["run-browser", "--input", "--replay"])
            self.assertEqual(first[1:4], last[1:4])
            self.assertFalse(Path(last[-1]).parent.exists())

    @unittest.skipUnless(BINARY, "build the CLI and set ATOMLOOM_TEST_BINARY")
    def test_pure_gate_and_read_only_text(self):
        engine = Engine(BINARY)
        doc, inputs = load("formula"), load("input")
        doc["steps"][2]["with"]["enabled"]["ref"] = "steps.gate"
        doc["steps"].append({"id": "gate", "use": "logic.and@1.0.0",
                             "with": {"a": {"ref": "steps.ready"}, "b": {"value": False}}})
        doc["inputs"]["metadata"] = "object"
        inputs.update(label="A & <B>", metadata={"z": 2, "a": ["<X>", "a\u2028b"]})
        got = engine.replay_browser(doc, inputs, replies=load("replay"))
        self.assertEqual(got["steps"], ["page", "ready", "gate", "submit", "check"])
        self.assertEqual(got["checks"], {"ready": True, "gate": False, "check": True})
        self.assertEqual(got["outputs"], dict(verified=True, delivery="skipped"))
        with tempfile.TemporaryDirectory() as tmp:
            path = Path(tmp) / "look.loom"
            path.write_text('''loom 1;
formula look;
input url: string;
let page = browser.open_page@1.0.0(url = $inputs.url);
let state = browser.text_matches@1.0.0(url = $steps.page, selector = "#name", text = "OK");
output verified = $steps.state;''')
            read = engine.replay_browser(path, {"url": "https://example.invalid/"}, replies={"state": False})
        self.assertEqual(read["outputs"], {"verified": False})
        self.assertNotIn("delivery", read)
