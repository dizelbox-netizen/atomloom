import hashlib
import json
import os
import unittest
from pathlib import Path
from unittest.mock import patch

from atomloom import Engine, EngineError

PROJECT = Path(__file__).resolve().parents[2]
BINARY = os.getenv("ATOMLOOM_TEST_BINARY")


class ClientTest(unittest.TestCase):
    def test_missing_binary(self):
        with self.assertRaises(EngineError) as cm:
            Engine("/nonexistent/atomloom-test").catalog()
        self.assertEqual(cm.exception.code, "engine_unavailable")

    @unittest.skipUnless(BINARY, "build the Go binary and set ATOMLOOM_TEST_BINARY")
    def test_real_engine(self):
        engine = Engine(BINARY)
        f = {
            "schema": 1, "name": "echo", "inputs": {"text": "string"},
            "steps": [],
            "outputs": {"result": {"ref": "inputs.text"}},
        }
        self.assertTrue(engine.validate(f, {"text": "ok"})["valid"])
        self.assertEqual(engine.run(f, {"text": "Привет"}), {"result": "Привет"})
        with self.assertRaises(EngineError) as cm:
            engine.run(f, {"text": False})
        self.assertEqual(cm.exception.code, "invalid_input")
        example = PROJECT / "examples" / "local-dashboard"
        report = engine.check_app(example / "app.json", packs=[example / "status.pack.json"])
        self.assertEqual(len(report["routes"]), 3)


    def test_pack_argv_and_validation(self):
        engine = Engine()
        first = Path("first pack.json")
        second = Path("--other pack.json")
        pins = [(first, "a" * 64), (second, "0" * 64)]
        for method, prefix in ((engine.run, ("f.json", {})), (engine.validate, ("f.json",)),
                               (engine.explain, ("f.json",))):
            with patch.object(engine, "_call", return_value={}) as call:
                method(*prefix, pinned_packs=pins)
                self.assertEqual(call.call_args.args[0][-6:], [
                    "--pack", str(first.absolute()), pins[0][1],
                    "--pack", str(second.absolute()), pins[1][1],
                ])
        for value, code in (
            (None, "invalid_input"),
            ("naked argument", "invalid_input"),
            ([("file", "A" * 64)], "invalid_input"),
            ([("file", "0" * 63)], "invalid_input"),
            ([("file", "0" * 64 + "\n")], "invalid_input"),
            ([("file", 0)], "invalid_input"),
            ([("file", "0" * 64, "extra")], "invalid_input"),
            ([("", "0" * 64)], "invalid_input"),
            ([("bad\0path", "0" * 64)], "invalid_input"),
            ([(b"bytes", "0" * 64)], "invalid_input"),
            (pins[:1] * 33, "limit"),
        ):
            with self.subTest(value=value), patch.object(engine, "_call") as call:
                with self.assertRaises(EngineError) as cm:
                    engine.run("f.json", {}, pinned_packs=value)
                self.assertEqual(cm.exception.code, code)
                call.assert_not_called()

    @unittest.skipUnless(BINARY, "build the Go binary and set ATOMLOOM_TEST_BINARY")
    def test_real_engine_ordered_pinned_packs(self):
        engine = Engine(BINARY)
        root = PROJECT / "examples" / "pinned-map"
        formula = root / "flow.loom.json"
        inputs = json.loads((root / "input.json").read_text(encoding="utf-8"))
        expected = json.loads((root / "expected.json").read_text(encoding="utf-8"))
        paths = (root / "lookup.pack.json", root / "mapper.pack.json")
        pins = tuple((path, hashlib.sha256(path.read_bytes()).hexdigest()) for path in paths)

        validated = engine.validate(formula, inputs, pinned_packs=pins)
        self.assertTrue(validated["valid"])
        self.assertTrue(validated["inputs_checked"])
        self.assertEqual(engine.explain(formula, pinned_packs=pins)["hash"], validated["hash"])
        outputs = engine.run(formula, inputs, pinned_packs=pins)
        self.assertEqual(outputs, expected)
        exact = outputs["checked"][0]["value"]["amount"]
        self.assertIs(type(exact), int)
        self.assertEqual(exact, 9223372036854775807)

        for rejected, code in (
            ((), "invalid_version"),
            (pins[::-1], "invalid_version"),
            (((paths[0], "0" * 64), pins[1]), "conflict"),
            (((root / "missing.pack.json", pins[0][1]), pins[1]), "source_unavailable"),
        ):
            with self.subTest(rejected=rejected):
                with self.assertRaises(EngineError) as cm:
                    engine.run(formula, inputs, pinned_packs=rejected)
                self.assertEqual(cm.exception.code, code)
