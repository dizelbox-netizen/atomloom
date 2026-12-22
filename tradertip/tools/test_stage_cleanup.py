"""Check cache ownership in release verification scripts without opening an archive."""
from pathlib import Path
import os
from runpy import run_path
import subprocess
import tempfile
import unittest
from unittest.mock import patch

TOOLS = Path(__file__).resolve().parent
# Number of go test and node --check commands for each staged release.
STAGES = {
    'lab_sizing/stage.py': (1, 4),
    'lab_queue/stage.py': (2, 2),
    'lab_terminal/stage.py': (2, 7),
    'lab_queue/stage_replay.py': (1, 1),
}


class StageCleanup(unittest.TestCase):
    def exercise(self, name, fail):
        check_source = run_path(str(TOOLS / name))['check_source']
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp).resolve()
            source = root / 'prepared source'
            scratch = root / 'scratch'
            shared = root / 'other build'
            for path in (source, scratch, shared):
                path.mkdir()
            (shared / 'keep').write_text('shared')
            (source / 'keep').write_text('source')
            calls = []
            workspaces = set()

            def simulate(args, *, env, check, cwd=None):
                self.assertTrue(check)
                self.assertIn(args[:2], (['go', 'test'], ['node', '--check']))
                if args[0] == 'go':
                    self.assertEqual(cwd, source)
                    self.assertIn('-mod=readonly', args)
                for key in ('GOPROXY', 'GOWORK', 'GOENV'):
                    self.assertEqual(env[key], 'off')
                self.assertNotIn('GOCACHEPROG', env)
                work = Path(env['TT_BUILD_DIR'])
                self.assertTrue(work.is_relative_to(scratch))
                workspaces.add(work)
                for key in ('TMPDIR', 'GOCACHE', 'GOTMPDIR'):
                    target = Path(env[key])
                    self.assertEqual(target.parent, work)
                    (target / 'generated').touch()
                calls.append(args[0])
                if fail == args[0]:
                    raise subprocess.CalledProcessError(17, args)

            shared_env = dict(GOCACHE=str(shared), GOTMPDIR=str(shared), GOCACHEPROG='forbidden')
            with patch.dict(os.environ, shared_env), patch.object(tempfile, 'tempdir', str(scratch)), \
                    patch.object(subprocess, 'run', side_effect=simulate):
                if fail:
                    with self.assertRaises(subprocess.CalledProcessError) as raised:
                        check_source(source)
                    self.assertEqual(raised.exception.returncode, 17)
                else:
                    check_source(source)
                    self.assertEqual((calls.count('go'), calls.count('node')), STAGES[name])
            self.assertEqual(len(workspaces), 1)
            self.assertEqual(list(scratch.iterdir()), [])
            for folder, content in ((shared, 'shared'), (source, 'source')):
                self.assertEqual(list(folder.iterdir()), [folder / 'keep'])
                self.assertEqual((folder / 'keep').read_text(), content)

    def test_success(self):
        for name in STAGES:
            with self.subTest(name=name):
                self.exercise(name, None)

    def test_failure(self):
        for name in STAGES:
            for tool in ('go', 'node'):
                with self.subTest(name=name, tool=tool):
                    self.exercise(name, tool)


if __name__ == '__main__':
    unittest.main()
