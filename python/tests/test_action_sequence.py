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
ROOT = Path(__file__).resolve().parents[2] / "examples"


def scenario():
    def load(name):
        return json.loads((ROOT / "browser-action" / (name + ".json")).read_bytes())

    url = "https://example.invalid/status"
    lookup = {
        "schema": 1, "name": "lookup", "inputs": {"url": "string"},
        "steps": [
            {"id": "load", "use": "http.get@1.0.0", "with": {"url": {"ref": "inputs.url"}}},
            {"id": "check", "use": "logic.equal_string@1.0.0",
             "with": {"a": {"ref": "steps.load"}, "b": {"value": "Finish"}}},
        ],
        "outputs": {"label": {"ref": "steps.load"}, "verified": {"ref": "steps.check"}},
    }
    browser, inputs = load("formula"), load("input")
    browser["inputs"]["metadata"] = "object"
    inputs["metadata"] = {"value": [2**63 - 1, -(2**63), "<>&\u2028\u2029"]}
    spec = {"schema": 1, "stages": [
        {"id": "read", "profile": "http-read", "document": lookup, "input": {"url": url},
         "gets": [{"step": "load", "url": url}]},
        {"id": "finish", "profile": "browser", "document": browser, "input": inputs,
         "bind": {"label": {"stage": "read", "output": "label"}}},
    ]}
    return spec, {"schema": 1, "stages": {"read": {"load": "Finish"}, "finish": load("replay")}}


class SequenceTest(unittest.TestCase):
    def test_no_live_options_or_unknown_fields(self):
        client = Engine()
        spec, replies = scenario()
        with patch.object(client, "_call") as call:
            for extra in ({"driver": "secret"}, {"bearer": "secret"}, {"mode": "live"}, {"scope": "x"}):
                bad = copy.deepcopy(spec)
                bad["stages"][1].update(extra)
                with self.assertRaises(EngineError) as err:
                    client.plan_action_sequence(bad)
                self.assertNotIn("secret", str(err.exception))
            for bad in (dict(spec, schema=True), dict(spec, stages=[]), dict(spec, stages=spec["stages"] * 2)):
                with self.assertRaises(EngineError):
                    client.plan_action_sequence(bad)
            for bad in (None, dict(replies, schema=True), dict(replies, stages={"read": {}}),
                        dict(replies, stages=dict(replies["stages"], read={"load": False}))):
                with self.assertRaises(EngineError):
                    client.replay_action_sequence(spec, replies=bad)
            with self.assertRaises(TypeError):
                client.replay_action_sequence(spec, replies=replies, driver="secret")
            with self.assertRaises(EngineError):
                client.replay_action_sequence(spec, replies=replies, expect_scope="wrong")
            call.assert_not_called()

    @unittest.skipUnless(BINARY, "build the CLI and set ATOMLOOM_TEST_BINARY")
    def test_typed_transfer_stop_and_skip(self):
        spec, replies = scenario()
        client = Engine(BINARY)
        plan = client.plan_action_sequence(spec)
        pin = plan["scope_sha256"]
        self.assertEqual(plan["stages"][1]["bind"], spec["stages"][1]["bind"])
        for label, ready, check, stop in (("Finish", True, True, None), ("Finish", False, True, None),
                                           ("Finish", True, False, "finish"), ("Hold", True, True, "read")):
            replies["stages"]["read"]["load"] = label
            replies["stages"]["finish"] = dict(ready=ready, check=check)
            got = client.replay_action_sequence(spec, replies=replies, expect_scope=pin)
            self.assertIs(got["verified"], stop is None)
            self.assertEqual(got.get("stopped_at"), stop)
            self.assertEqual(len(got["stages"]), 1 if stop == "read" else 2)
            if stop != "read":
                self.assertEqual(got["stages"][1]["delivery"], "simulated" if ready else "skipped")
        with tempfile.TemporaryDirectory() as tmp:
            source, data = Path(tmp) / "src.json", Path(tmp) / "replies.json"
            source.write_text(json.dumps(spec, sort_keys=True, indent=2))
            data.write_text(json.dumps(replies))

            async def run():
                engine = AsyncEngine(BINARY)
                self.assertEqual(await engine.plan_action_sequence(source), plan)
                self.assertEqual(await engine.replay_action_sequence(source, replies=data, expect_scope=pin), got)
            asyncio.run(run())

    @unittest.skipUnless(BINARY, "build the CLI and set ATOMLOOM_TEST_BINARY")
    def test_snapshot_and_reviewed_value(self):
        client = Engine(BINARY)
        spec, replies = scenario()
        plan = client.plan_action_sequence(spec)
        original = client._call
        seen = []

        def change_input(args, **kwargs):
            seen.append(Path(args[1]))
            answer = original(args, **kwargs)
            spec["stages"][1]["input"]["label"] = "Other"
            replies["stages"]["finish"]["ready"] = False
            return answer

        with patch.object(client, "_call", side_effect=change_input):
            result = client.replay_action_sequence(spec, replies=replies, expect_scope=plan["scope_sha256"])
        self.assertEqual(result["stages"][-1]["delivery"], "simulated")
        self.assertEqual(len(seen), 2)
        self.assertEqual(seen[0], seen[1])
        self.assertFalse(seen[0].parent.exists())
        for pin in (plan["scope_sha256"], None):
            with self.assertRaises(EngineError) as err:
                client.replay_action_sequence(spec, replies=replies, expect_scope=pin)
            self.assertEqual(err.exception.code, "conflict")

    @unittest.skipUnless(BINARY, "build the CLI and set ATOMLOOM_TEST_BINARY")
    def test_reject_mixed_plans_and_forged_receipts(self):
        client = Engine(BINARY)
        spec, replies = scenario()
        plan = client.plan_action_sequence(spec)
        result = client.replay_action_sequence(spec, replies=replies)
        for index, change in ((1, {"bind": {}}), (1, {"verification_step": "ready"}),
                              (0, {"gets": []}), (0, {"requests": []}), (1, {"id": "other"}),
                              (0, {"inputs": {"url": "bool"}}), (0, {"credential": "hidden"})):
            bad = copy.deepcopy(plan)
            bad["stages"][index].update(change)
            with patch.object(client, "_call", return_value=bad) as call, self.assertRaises(EngineError) as err:
                client.replay_action_sequence(spec, replies=replies)
            self.assertEqual(err.exception.code, "invalid_engine_response")
            self.assertEqual(call.call_count, 1)
            self.assertFalse(Path(call.call_args.args[0][1]).parent.exists())
        bad_rows = []
        for index, change in ((0, {"outputs": {"verified": True, "label": "Other"}}),
                              (0, {"outputs": {"verified": False, "label": "Finish"}}),
                              (1, {"delivery": "attempted"}), (1, {"checks": {}}),
                              (1, {"plan_sha256": "0" * 64}), (0, {"steps": ["load"]})):
            bad = copy.deepcopy(result)
            bad["stages"][index].update(change)
            bad_rows.append(bad)
        for bad in [*bad_rows, dict(result, mode="live"), dict(result, verified=1),
                    dict(result, scope_sha256="9" * 64), dict(result, stages=result["stages"][:1]),
                    dict(result, stopped_at="read"), dict(result, stages=result["stages"][::-1])]:
            with patch.object(client, "_call", side_effect=[plan, bad]) as call, self.assertRaises(EngineError) as err:
                client.replay_action_sequence(spec, replies=replies)
            self.assertEqual(err.exception.code, "invalid_engine_response")
            self.assertFalse(Path(call.call_args.args[0][1]).parent.exists())

    @unittest.skipUnless(BINARY, "build the CLI and set ATOMLOOM_TEST_BINARY")
    def test_browser_then_http_action_example(self):
        path = ROOT / "action-sequence"
        client = Engine(BINARY)
        source = path / "sequence.json"
        data = json.loads((path / "replies.json").read_bytes())
        plan = client.plan_action_sequence(source)
        self.assertEqual([n["method"] for n in plan["stages"][1]["requests"]], ["GET", "POST", "GET"])
        for before, after, delivery, verified in (("pending", "done", "simulated", True),
                                                  ("pending", "pending", "simulated", False),
                                                  ("done", "done", "skipped", True)):
            data["stages"]["record"].update(before=before, after=after)
            result = client.replay_action_sequence(source, replies=data, expect_scope=plan["scope_sha256"])
            self.assertIs(result["verified"], verified)
            self.assertEqual(result["stages"][1]["delivery"], delivery)
        for bad in ({"post": {}}, {"gets": []}, {"requests": []}):
            altered = copy.deepcopy(plan)
            altered["stages"][1].update(bad)
            with patch.object(client, "_call", return_value=altered), self.assertRaises(EngineError):
                client.plan_action_sequence(source)
