import asyncio
from dataclasses import FrozenInstanceError
from hashlib import sha256
import json
import os
from pathlib import Path
import sys
import tempfile
import unittest

from atomloom import DraftSplitReport, Engine, EngineError
from atomloom.async_engine import AsyncEngine

_OLD = "f2ee29bd6a82600f963b851512b22cc888b5b8b59cd8b9c33f9278c79273cf4a"
_NEW = "a19403c7b89d54f3ffe1b667199aabc1225cfe73251974d3b522cd6878db1d3d"
_PINS = dict(expect_incumbent=_OLD, expect_candidate=_NEW, expect_contract="a"*64,
             expect_regression="b"*64, expect_fresh="c"*64)


def _report():
    def side(pin, correct):
        return dict(status="draft", plan_hash=pin, static_steps=2, correct=correct, wrong=2-correct, failed=0)

    def suite(correct, delta):
        return dict(status="draft_comparison", cases=2, incumbent=side(_OLD, correct), candidate=side(_NEW, correct),
                    output_disagreements=2*delta, execution_disagreements=0, regressions=delta, improvements=delta)

    return dict(status="draft_split_comparison", regression=suite(2, 0), fresh=suite(1, 1))


def _wire(report):
    return (json.dumps(report, separators=(",", ":"))+"\n").encode("utf-8")


@unittest.skipUnless(os.name == "posix", "POSIX bounded sync collector")
class PinnedSplit(unittest.TestCase):
    def test_synthetic_subprocess_sync_async_and_refusals(self):
        with tempfile.TemporaryDirectory() as work:
            root = Path(work)
            paths = [root/f"{i}.json" for i in range(5)]
            flags = sum(([name.replace("expect_", "--expect-"), pin] for name, pin in _PINS.items()), [])
            argv = ["compare-drafts-split", *map(str, paths), *flags]
            child = root/"fake-cli"
            stdout, stderr, record, exitfile = (root/k for k in ("stdout", "stderr", "child-started", "exit"))
            child.write_text(
                "#!"+sys.executable+"\nimport os,sys\nfrom pathlib import Path\n"
                f"Path({str(record)!r}).touch()\n"
                f"assert sys.argv[1:] == {argv!r}\n"
                f"os.write(1,Path({str(stdout)!r}).read_bytes())\n"
                f"os.write(2,Path({str(stderr)!r}).read_bytes())\n"
                f"sys.exit(int(Path({str(exitfile)!r}).read_bytes()))\n",
                encoding="utf-8",
            )
            child.chmod(0o700)
            sync, async_engine = Engine(child), AsyncEngine(child)

            def sync_call(paths=paths, pins=_PINS):
                return sync.compare_drafts_split(*paths, **pins)

            def async_call(paths=paths, pins=_PINS):
                return asyncio.run(async_engine.compare_drafts_split(*paths, **pins))

            def set_response(out, err=b"", code=0):
                stdout.write_bytes(out)
                stderr.write_bytes(err)
                exitfile.write_text(str(code), encoding="ascii")

            result = _report()
            set_response(_wire(result))
            for call in (sync_call, async_call):
                with self.subTest(call=call.__name__):
                    record.unlink(missing_ok=True)
                    for invalid_paths, invalid_pins in [
                        (["-", *paths[1:]], _PINS),
                        (paths, {**_PINS, "expect_candidate": "A"*64}),
                    ]:
                        with self.assertRaisesRegex(EngineError, "^AtomLoom: invalid_input$"):
                            call(invalid_paths, invalid_pins)
                        self.assertFalse(record.exists())
                    got = call()
                    self.assertIsInstance(got, DraftSplitReport)
                    self.assertEqual((got.regression.incumbent.correct, got.fresh.improvements, got.fresh.regressions), (2, 1, 1))
                    with self.assertRaises(FrozenInstanceError):
                        got.fresh.regressions = 0
                    bad_pin = _report()
                    bad_pin["fresh"]["candidate"]["plan_hash"] = _OLD
                    bad_count = _report()
                    bad_count["fresh"]["improvements"] = True
                    bad_relation = _report()
                    bad_relation["fresh"]["regressions"] = 0
                    for body in (_wire(bad_pin), _wire(bad_count), _wire(bad_relation),
                                 _wire(result)[:-1], _wire(result)+b"{}\n",
                                 _wire(result).replace(b'{"status":', b'{"status":"duplicate","status":', 1)):
                        set_response(body)
                        with self.assertRaisesRegex(EngineError, "^AtomLoom: invalid_engine_response$"):
                            call()
                    set_response(b"x"*4097)
                    with self.assertRaisesRegex(EngineError, "^AtomLoom: output_limit$"):
                        call()
                    set_response(_wire(result), b'{"code":"conflict","note":"PRIVATE"}\n', 1)
                    with self.assertRaisesRegex(EngineError, "^AtomLoom: conflict$"):
                        call()
                    set_response(_wire(result))

    @unittest.skipUnless(os.getenv("ATOMLOOM_SPLIT_TEST_BIN") and os.getenv("ATOMLOOM_SPLIT_TEST_FIXTURE"),
                         "set exact compatible stock CLI and calibration-slope-split directory")
    def test_exact_native_fixture(self):
        kit = Path(os.environ["ATOMLOOM_SPLIT_TEST_FIXTURE"]).resolve()
        binary = os.environ["ATOMLOOM_SPLIT_TEST_BIN"]
        files = [kit/name for name in ("contract.json", "ordinary.loom", "robust.loom", "regression.json", "fresh.json")]
        pins = dict(expect_incumbent=_OLD, expect_candidate=_NEW,
                    **{key: sha256(files[index].read_bytes()).hexdigest() for key,index in
                       (("expect_contract", 0), ("expect_regression", 3), ("expect_fresh", 4))})
        expected = Engine(binary).compare_drafts_split(*files, **pins)
        actual = asyncio.run(AsyncEngine(binary).compare_drafts_split(*files, **pins))
        self.assertEqual(actual, expected)
        self.assertEqual((actual.regression.incumbent.correct, actual.regression.candidate.correct), (2, 2))
        self.assertEqual((actual.fresh.output_disagreements, actual.fresh.regressions, actual.fresh.improvements), (2, 1, 1))
        with self.assertRaisesRegex(EngineError, "^AtomLoom: conflict$"):
            Engine(binary).compare_drafts_split(*files, **{**pins, "expect_candidate":_OLD})
        with tempfile.TemporaryDirectory() as work:
            changed = Path(work)/"fresh.json"
            changed.write_bytes(files[4].read_bytes()+b"\n")
            with self.assertRaisesRegex(EngineError, "^AtomLoom: conflict$"):
                asyncio.run(AsyncEngine(binary).compare_drafts_split(*files[:4], changed, **pins))


if __name__ == "__main__":
    unittest.main()
