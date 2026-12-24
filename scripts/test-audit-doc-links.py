from pathlib import Path
import importlib.util
import tempfile
import unittest

spec = importlib.util.spec_from_file_location("doc_links", Path(__file__).with_name("audit-doc-links.py"))
assert spec is not None and spec.loader is not None
checker = importlib.util.module_from_spec(spec)
spec.loader.exec_module(checker)


class DocLinkTests(unittest.TestCase):
    def test_scope_and_no_external_fetch(self):
        previous = checker.ROOT
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            try:
                checker.ROOT = root
                (root / "exists.md").write_text("# file\n")
                p = root / "README.md"
                p.write_text("[ok](exists.md#anchor)\n[missing](absent.md)\n"
                             "[outside](../outside.md)\n[net](https://example.invalid)\n"
                             "[anchor](#local)\n```md\n[code](not-a-link.md)\n```\n")
                result = checker.audit([checker.relative_source("README.md")])
                self.assertEqual(result["local_links"], 3)
                self.assertEqual(result["external_or_scheme_skipped"], 1)
                self.assertEqual(result["fragment_only_skipped"], 1)
                self.assertEqual([x["reason"] for x in result["issues"]],
                                 ["missing", "unsafe_or_invalid_local_target"])
                alias = root / "alias.md"
                alias.symlink_to(p)
                for path in ("../README.md", "/README.md", "alias.md", "not.md"):
                    with self.assertRaises((OSError, ValueError)):
                        checker.relative_source(path)
            finally:
                checker.ROOT = previous


if __name__ == "__main__":
    unittest.main()
