"""Verify the working-directory observer with our own temporary files."""
import os
from pathlib import Path
import sys
import tempfile
import unittest
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).resolve().parent))
import go_work_activity as observer
from clean_build import workspace


class Observer(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name).resolve()
        replacement = patch.object(observer, 'ROOT', self.root)
        replacement.start()
        self.addCleanup(replacement.stop)
        self.folder = self.root/'go-build123'
        self.folder.mkdir(mode=0o700)
        self.unit = self.folder/'b007'
        self.unit.mkdir()
        self.item = self.unit/'importcfg'
        self.item.touch()

    def test_scope(self):
        (self.unit/'embedcfg').symlink_to(self.item)
        (self.unit/'source.go').touch()
        (self.root/'go-build1234').symlink_to(self.folder, target_is_directory=True)
        (self.root/'go-build-sample').mkdir(mode=0o700)
        public = self.root/'go-build56'
        public.mkdir()
        public.chmod(0o755)
        self.assertEqual(set(observer.jobs()), {self.folder})
        self.assertEqual(set(observer.targets(self.folder)), {self.folder, self.unit, self.item})

    @unittest.skipUnless(sys.platform == 'darwin', 'requires macOS lsof')
    def test_access_mode(self):
        key = observer.jobs()[self.folder]
        files = {str(p): key for p in observer.targets(self.folder)}
        owner = [(str(os.getpid()), 'go', 'test')]
        with patch.object(observer.activity, 'processes', return_value=owner):
            for mode in ('w', 'r'):
                with self.subTest(mode=mode), self.item.open(mode):
                    self.assertEqual(list(observer.users(files)), [(key, 'test', mode == 'w')])

    def test_private_build_is_removed(self):
        with workspace() as env:
            private = Path(env['TT_BUILD_DIR'])
            for key in ('GOCACHE', 'GOTMPDIR', 'TMPDIR'):
                work = Path(env[key])/'go-build012'
                work.mkdir(mode=0o700)
                (work/'_pkg_.a').touch()
            self.assertEqual(set(observer.jobs()), {self.folder})
        self.assertFalse(private.exists())
        self.assertTrue(self.item.exists())


if __name__ == '__main__':
    unittest.main()
