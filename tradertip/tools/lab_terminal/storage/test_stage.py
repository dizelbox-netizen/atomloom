import io
import json
from pathlib import Path
import tarfile
from tempfile import TemporaryDirectory
import unittest
from unittest.mock import patch

from tools.lab_terminal.storage import stage


class StageTest(unittest.TestCase):
    def setUp(self):
        tmp = TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name).resolve()
        self.work = self.root / 'work'
        self.manifest = self.root / 'dashboard-r807-source-files.json'
        self.archive = self.root / 'dashboard-r807-source.tar.gz'
        data = b'package main\n'
        name = 'main.go'
        self.manifest.write_text(json.dumps({name: stage.digest(data)}))
        with tarfile.open(self.archive, 'w:gz') as bundle:
            item = tarfile.TarInfo(name)
            item.size = len(data)
            bundle.addfile(item, io.BytesIO(data))
        patched = patch.multiple(stage, RELEASE=self.root, SOURCE=stage.digest(self.manifest.read_bytes()),
                                 SOURCE_ARCHIVE=stage.digest(self.archive.read_bytes()))
        patched.start()
        self.addCleanup(patched.stop)

    def test_current_release_without_old_files(self):
        source = stage.stage(self.work)
        self.assertEqual((source / 'main.go').read_text(), 'package main\n')
        self.assertEqual((self.work / self.manifest.name).read_bytes(), self.manifest.read_bytes())

    def test_archive_mismatch_is_not_a_fallback(self):
        self.archive.write_bytes(b'changed')
        with self.assertRaisesRegex(ValueError, 'Digest mismatch for dashboard-r807'):
            stage.stage(self.work)

    def test_missing_manifest_is_not_a_fallback(self):
        self.manifest.unlink()
        with self.assertRaises(FileNotFoundError) as error:
            stage.stage(self.work)
        self.assertEqual(Path(error.exception.filename), self.manifest)

    def test_untrusted_archive_cannot_change_source(self):
        self.manifest.write_text(json.dumps({'main.go': stage.digest(b'other')}))
        with patch.object(stage, 'SOURCE', stage.digest(self.manifest.read_bytes())):
            with self.assertRaisesRegex(ValueError, 'Source mismatch'):
                stage.stage(self.work)
        self.assertFalse((self.work / 'source/main.go').exists())

    def test_unavailable_release_tries_original_inputs(self):
        self.manifest.unlink()
        self.archive.unlink()
        with self.assertRaises(FileNotFoundError) as error:
            stage.stage(self.work)
        self.assertEqual(Path(error.exception.filename).name, 'dashboard-r805-source-files.json')
