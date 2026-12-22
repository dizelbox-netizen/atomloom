"""Regression checks for build ownership, failures and cancellation."""
from pathlib import Path
import os
import signal
import subprocess
import sys
import tempfile
import unittest

TOOL = Path(__file__).with_name('clean_build.py').resolve()
CHILD = """
import os,sys,time
from pathlib import Path
here=Path(os.environ['TT_BUILD_DIR'])
for n in ('GOCACHE','GOTMPDIR','TMPDIR'):
    d=Path(os.environ[n])
    assert d.parent==here and not list(d.iterdir())
    (d/'generated').write_text('generated')
assert 'GOCACHEPROG' not in os.environ
(here/'link').symlink_to(Path.cwd()/'shared',target_is_directory=True)
Path('result').write_text('keep')
print(here,flush=True)
if sys.argv[1]=='wait':
    time.sleep(30)
sys.exit(int(sys.argv[1]))
"""


class BuildCleanup(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.root = Path(self.tmp.name).resolve()
        for name in ('shared', 'temp'):
            (self.root/name).mkdir()
        (self.root/'shared/keep').write_text('untouched')
        self.env = dict(os.environ, TMPDIR=str(self.root/'temp'), GOCACHE=str(self.root/'shared'),
                        GOCACHEPROG='do-not-run', GOTMPDIR=str(self.root/'shared'))

    def start(self, value):
        return subprocess.Popen([sys.executable, '-IB', str(TOOL), '--', sys.executable,
                                 '-IB', '-c', CHILD, value], env=self.env, cwd=self.root,
                                stdout=subprocess.PIPE, text=True)

    def intact(self):
        self.assertEqual((self.root/'result').read_text(), 'keep')
        self.assertEqual(list((self.root/'temp').iterdir()), [])
        self.assertEqual((self.root/'shared/keep').read_text(), 'untouched')
        self.assertEqual(len(list((self.root/'shared').iterdir())), 1)

    def test_exit(self):
        for status in (0, 7):
            with self.subTest(status=status), self.start(str(status)) as p:
                out,_=p.communicate(timeout=15)
                self.assertEqual(p.returncode,status)
                self.assertFalse(Path(out.strip()).exists())
                self.intact()

    def test_parallel_cancel(self):
        with self.start('wait') as p:
            folder=Path(p.stdout.readline().strip())
            self.assertEqual(folder.parent.parent, self.root/'temp')
            with self.start('0') as other:
                out,_=other.communicate(timeout=15)
                self.assertEqual(other.returncode,0)
                self.assertFalse(Path(out.strip()).exists())
            self.assertTrue(folder.exists())
            p.terminate()
            self.assertEqual(p.wait(timeout=10),128+signal.SIGTERM)
            self.assertFalse(folder.exists())
            self.intact()


if __name__ == '__main__':
    unittest.main()
