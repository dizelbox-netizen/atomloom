import asyncio
import json
import os
import subprocess
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

from atomloom import AsyncEngine, Engine, EngineError

BINARY = os.getenv("ATOMLOOM_TEST_BINARY")
URL = "https://example.invalid/jobs/7"
INPUT = {"url": URL}
GETS = [{"step": step, "url": URL} for step in ("before", "after")]
ALLOW = {"schema": 1, "gets": GETS}
POST = {"step": "finish", "url": URL + "/finish", "body": {"state": "done"}}
ACTION = dict(ALLOW, post=POST)
REPLIES = {"schema": 1, "replies": [{"step": "before", "body": "pending"}, {"step": "after", "body": "done"}]}
READ = {"schema": 1, "name": "read", "inputs": {"url": "string"}, "steps": [
    {"id": "before", "use": "http.get@1.0.0", "with": {"url": {"ref": "inputs.url"}}},
    {"id": "after", "use": "http.get@1.0.0", "with": {"url": {"ref": "inputs.url"}}, "depends_on": ["before"]},
], "outputs": {"first": {"ref": "steps.before"}, "last": {"ref": "steps.after"}}}
WRITE = dict(READ, name="finish_job", steps=[
    READ["steps"][0],
    {"id": "ready", "use": "logic.equal_string@1.0.0",
     "with": {"a": {"ref": "steps.before"}, "b": {"value": "pending"}}},
    {"id": "finish", "use": "http.post_json_if@1.0.0", "with": {
        "url": {"value": POST["url"]}, "body": {"value": POST["body"]}, "enabled": {"ref": "steps.ready"}}},
    dict(READ["steps"][1], depends_on=["finish"]),
    {"id": "check", "use": "logic.equal_string@1.0.0",
     "with": {"a": {"ref": "steps.after"}, "b": {"value": "done"}}},
], outputs={"verified": {"ref": "steps.check"}})
RECEIPT = {"delivery": "simulated", "plan_sha256": "a" * 64, "outputs": {"verified": True},
           "steps": ["before", "ready", "finish", "after", "check"]}


class HTTPReplayTest(unittest.TestCase):
    def test_malformed_receipt_dependencies_never_reach_cli(self):
        engine = Engine()
        original = WRITE["steps"][0]
        bad_steps = [dict(original, depends_on=None), dict(original, depends_on=[5]),
                     dict(original, **{"with": []}),
                     dict(original, **{"with": {"url": {"ref": False}}}),
                     dict(original, **{"with": {"url": {"value": URL, "ref": "inputs.url"}}})]
        with patch.object(engine, "_call") as run:
            for steps in [[original, *WRITE["steps"]], *[[bad, *WRITE["steps"][1:]] for bad in bad_steps]]:
                with self.assertRaises(EngineError) as cm:
                    engine.replay_http_action(dict(WRITE, steps=steps), INPUT, manifest=ACTION, replies=REPLIES)
                self.assertEqual(cm.exception.code, "invalid_input")
            run.assert_not_called()

    def test_explicit_replay_only_and_cleanup(self):
        engine = Engine("local")
        files = []

        def invoke(args, *, strict_json):
            self.assertTrue(strict_json)
            self.assertEqual(args[::2], ["run-http-action", "--input", "--allow-action", "--replay"])
            files.extend(map(Path, args[1::2]))
            self.assertTrue(all(p.is_absolute() for p in files))
            self.assertEqual([json.loads(p.read_bytes()) for p in files], [WRITE, INPUT, ACTION, REPLIES])
            return RECEIPT

        with patch.object(engine, "_call", side_effect=invoke):
            self.assertEqual(engine.replay_http_action(WRITE, INPUT, manifest=ACTION, replies=REPLIES), RECEIPT)
        self.assertTrue(all(not p.parent.exists() for p in files))

    def test_bad_inputs_do_not_start_a_process(self):
        engine = Engine()
        with patch.object(engine, "_call") as run:
            for bad in (None, {}, {"schema": 1, "replies": []}, dict(REPLIES, schema=True),
                        dict(REPLIES, replies=REPLIES["replies"][::-1]),
                        dict(REPLIES, replies=[REPLIES["replies"][0], {"step": "after", "body": None}])):
                with self.assertRaises(EngineError):
                    engine.replay_http_action(WRITE, INPUT, manifest=ACTION, replies=bad)
            for bad in (ALLOW, dict(ACTION, extra="x"), dict(ACTION, post=dict(POST, step="before")),
                        dict(ACTION, post=dict(POST, body=[])), dict(ACTION, post=dict(POST, body={"n": 1.5}))):
                with self.assertRaises(EngineError):
                    engine.replay_http_action(WRITE, INPUT, manifest=bad, replies=REPLIES)
            with self.assertRaises(EngineError):
                engine.replay_http_sequence(READ, INPUT, manifest=ACTION, replies=REPLIES)
            with self.assertRaises(EngineError):
                engine.replay_http_action(WRITE, INPUT, manifest=ACTION, replies=REPLIES, expect_plan="short")
            run.assert_not_called()

    def test_receipt_must_match_document_and_replay(self):
        engine = Engine()
        for bad in (None, {}, dict(RECEIPT, extra=True), dict(RECEIPT, delivery="attempted"),
                    dict(RECEIPT, delivery="unknown"), dict(RECEIPT, plan_sha256="A" * 64),
                    dict(RECEIPT, outputs={"verified": 1}), dict(RECEIPT, outputs={"verified": False, "x": 1}),
                    dict(RECEIPT, steps=RECEIPT["steps"][1:]), dict(RECEIPT, steps=RECEIPT["steps"][::-1]),
                    dict(RECEIPT, steps=RECEIPT["steps"] + ["check"]),
                    dict(RECEIPT, steps=["ready", "before", "finish", "after", "check"]),
                    dict(RECEIPT, steps=["before", "other", "finish", "after", "check"])):
            with self.subTest(bad=bad), patch.object(engine, "_call", return_value=bad), self.assertRaises(EngineError) as cm:
                engine.replay_http_action(WRITE, INPUT, manifest=ACTION, replies=REPLIES)
            self.assertEqual(cm.exception.code, "invalid_engine_response")
        for bad in ([], None, {"first": "x"}, {"first": "x", "last": "y", "extra": "z"}):
            with patch.object(engine, "_call", return_value=bad), self.assertRaises(EngineError) as cm:
                engine.replay_http_sequence(READ, INPUT, manifest=ALLOW, replies=REPLIES)
            self.assertEqual(cm.exception.code, "invalid_engine_response")

    def test_strict_transport_and_errors_remove_files_and_diagnostics(self):
        for code, stdout, expected in ((0, b'{"first":1,"last":2,"last":3}', "invalid_engine_response"),
                                       (1, b"", "engine_failed")):
            response = subprocess.CompletedProcess([], code, stdout, b'{"code":"private-example","node":"private-node"}')
            with patch("subprocess.run", return_value=response) as run, self.assertRaises(EngineError) as cm:
                Engine().replay_http_sequence(READ, INPUT, manifest=ALLOW, replies=REPLIES)
            args = run.call_args.args[0][1:]
            self.assertEqual(args[::2], ["run-http-sequence", "--input", "--allow-gets", "--replay"])
            self.assertEqual(run.call_args.kwargs["stdin"], subprocess.DEVNULL)
            self.assertFalse(Path(args[1]).parent.exists())
            self.assertEqual((cm.exception.code, cm.exception.node), (expected, ""))
            self.assertNotIn("private", str(cm.exception))

    @unittest.skipUnless(BINARY, "build the CLI and set ATOMLOOM_TEST_BINARY")
    def test_real_cli_replay_both_transports(self):
        engine = Engine(BINARY)
        expected = {"first": "pending", "last": "done"}
        self.assertEqual(engine.replay_http_sequence(READ, INPUT, manifest=ALLOW, replies=REPLIES), expected)
        receipt = engine.replay_http_action(WRITE, INPUT, manifest=ACTION, replies=REPLIES)
        pin = receipt["plan_sha256"]
        self.assertEqual(receipt, dict(RECEIPT, plan_sha256=pin))
        for before, after, delivery, verified in (("done", "done", "skipped", True),
                                                   ("pending", "pending", "simulated", False)):
            replies = {"schema": 1, "replies": [{"step": "before", "body": before}, {"step": "after", "body": after}]}
            got = engine.replay_http_action(WRITE, INPUT, manifest=ACTION, replies=replies, expect_plan=pin)
            self.assertEqual(got, dict(receipt, delivery=delivery, outputs={"verified": verified}))

        async def check_async():
            client = AsyncEngine(BINARY)
            self.assertEqual(await client.replay_http_sequence(READ, INPUT, manifest=ALLOW, replies=REPLIES), expected)
            self.assertEqual(await client.replay_http_action(WRITE, INPUT, manifest=ACTION, replies=REPLIES,
                                                             expect_plan=pin), receipt)
        asyncio.run(check_async())

    @unittest.skipUnless(BINARY, "build the CLI and set ATOMLOOM_TEST_BINARY")
    def test_real_cli_rejects_permission_and_pin_mismatch(self):
        engine = Engine(BINARY)
        for bad in (dict(ACTION, post=dict(POST, body={})), dict(ACTION, post=dict(POST, url=URL)),
                    dict(ACTION, gets=[dict(GETS[0], url=URL + "/8"), GETS[1]])):
            with self.assertRaises(EngineError) as cm:
                engine.replay_http_action(WRITE, INPUT, manifest=bad, replies=REPLIES)
            self.assertEqual(cm.exception.code, "policy_denied")
        with self.assertRaises(EngineError) as cm:
            engine.replay_http_action(WRITE, INPUT, manifest=ACTION, replies=REPLIES, expect_plan="0" * 64)
        self.assertEqual(cm.exception.code, "conflict")

    @unittest.skipUnless(BINARY, "build the CLI and set ATOMLOOM_TEST_BINARY")
    def test_real_cli_four_local_files_and_empty_body(self):
        with tempfile.TemporaryDirectory() as tmp:
            source, data, allow, replies = (Path(tmp) / x for x in ("--read.loom", "data", "allow", "replies"))
            source.write_text("loom 1; formula peek; input url: string; "
                              "let before = http.get@1.0.0(url = $inputs.url); output got = $steps.before;")
            data.write_text(json.dumps(INPUT))
            allow.write_text(json.dumps(dict(ALLOW, gets=GETS[:1])))
            replies.write_text('{"schema":1,"replies":[{"step":"before","body":""}]}')
            result = Engine(BINARY).replay_http_sequence(source, data, manifest=allow, replies=replies)
            self.assertEqual(result, {"got": ""})
            replies.write_text('{"schema":1,"schema":1,"replies":[]}')
            with self.assertRaises(EngineError) as cm:
                Engine(BINARY).replay_http_sequence(source, data, manifest=allow, replies=replies)
            self.assertEqual(cm.exception.code, "invalid_input")
