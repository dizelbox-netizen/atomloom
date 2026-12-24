#!/usr/bin/env python3
"""Offline tests of the cookbook verification tool's trust boundaries."""
from pathlib import Path
import importlib.util
import hashlib
import json
import tempfile
import unittest

spec = importlib.util.spec_from_file_location(
    "cookbook_checker", Path(__file__).with_name("check-lab-cookbook.py"))
assert spec is not None and spec.loader is not None
checker = importlib.util.module_from_spec(spec)
spec.loader.exec_module(checker)


class CheckerTests(unittest.TestCase):
    def test_strict_json_and_type_comparison(self):
        for raw in (b'{"x":1,"x":2}', b'{"x":NaN}', b'{"x":Infinity}', b'\xff'):
            with self.assertRaises(checker.CheckError):
                checker.strict_json(raw)
        self.assertNotEqual(checker.canonical({"x": True}), checker.canonical({"x": 1}))
        self.assertNotEqual(checker.canonical({"x": 1}), checker.canonical({"x": 1.0}))
        self.assertEqual(checker.canonical({"b": 2, "a": 1}), checker.canonical({"a": 1, "b": 2}))

    def test_paths_and_exact_refs(self):
        old = checker.ROOT
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            try:
                checker.ROOT = root
                path = root / "examples" / "lab-one"
                path.mkdir(parents=True)
                p = path / "file.json"
                p.write_bytes(b'{"value":1}')
                ref = {"path": "examples/lab-one/file.json",
                       "sha256": hashlib.sha256(p.read_bytes()).hexdigest()}
                self.assertEqual(checker.check_ref(ref, "examples/lab-one/"), (p, p.read_bytes()))
                bad = dict(ref, sha256="0" * 64)
                with self.assertRaises(checker.CheckError):
                    checker.check_ref(bad, "examples/lab-one/")
                for name in ("/etc/passwd", "../file", "examples/../file",
                             "examples//file", "examples/./file", "examples\\file", "examples\nfile"):
                    with self.assertRaises(checker.CheckError):
                        checker.safe_relative(name)
                symlink = path / "external.json"
                symlink.symlink_to(p)
                with self.assertRaises(checker.CheckError):
                    checker.safe_relative("examples/lab-one/external.json")
                (root / "link").symlink_to(path, target_is_directory=True)
                with self.assertRaises(checker.CheckError):
                    checker.safe_relative("link/file.json")
                with self.assertRaises(checker.CheckError):
                    checker.read_local(p, 4)
            finally:
                checker.ROOT = old

    def test_index_schema_closed(self):
        p = "a" * 64
        lab = {"id": "lab-one", "title": "Example",
               "source": {"path": "examples/lab-one/flow.loom", "sha256": p},
               "portable": {"path": "examples/lab-one/flow.json", "sha256": p},
               "plan_sha256": p,
               "variants": [{"id": "base", "workspace": {"path": "examples/lab-one/workspace.json", "sha256": p},
                             "expected": {"path": "examples/lab-one/expected.json", "sha256": p}}]}
        doc = {"format": "atomloom.lab-cookbook", "version": 1, "fixture_kind": "synthetic", "labs": [lab]}
        self.assertEqual(checker.index_schema(doc), [lab])
        bad_docs = [dict(doc, version=True), dict(doc, fixture_kind="live"), dict(doc, labs=[lab, lab]),
                    dict(doc, other=True), dict(doc, labs=[dict(lab, variants=[])]),
                    dict(doc, labs=[dict(lab, source={"path": "other/path", "sha256": p})])]
        for bad in bad_docs:
            with self.assertRaises(checker.CheckError):
                checker.index_schema(bad)

    def test_default_command_allowlist(self):
        # Must reject a non-pure/general command before spawning any process.
        with self.assertRaises(checker.CheckError):
            checker.native(Path("/not/executed"), "serve")


if __name__ == "__main__":
    unittest.main()
