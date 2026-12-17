"""Only synthetic in-memory strings in a private directory."""
from pathlib import Path
import hashlib
import tempfile
import unittest
from .minute_versions import exact_pin


class MinuteVersions(unittest.TestCase):
    def setUp(self):
        work = tempfile.TemporaryDirectory()
        self.addCleanup(work.cleanup)
        self.root = Path(work.name)
        self.day = self.root / 'verified/2026/10/01'
        self.day.mkdir(parents=True)

    def add(self, volume, interval=1):
        data = ('2026-10-01T12:00:00+03:00\t10\t10\t10\t10\t' + volume +
                '\t@raw:{"schema":"raw_ohlcv_shares_v2","intervalMinutes":' + str(interval) + '}\n').encode()
        pin = hashlib.sha256(data).hexdigest()
        (self.day / ('AAA-' + pin + '.txt')).write_bytes(data)
        return pin

    def test_equal(self):
        self.add('1.003e+06')
        pin = self.add('1003000')
        self.assertEqual(exact_pin(self.root, 'AAA', '2026-10-01'), (pin, dict(variants=2, minutes=1)))

    def test_disagreement(self):
        self.add('1003001')
        self.add('1.003e+06')
        with self.assertRaises(ValueError):
            exact_pin(self.root, 'AAA', '2026-10-01')

    def test_interval(self):
        self.add('1', 5)
        with self.assertRaises(ValueError):
            exact_pin(self.root, 'AAA', '2026-10-01')

    def test_damage(self):
        pin = self.add('1')
        (self.day / ('AAA-' + pin + '.txt')).write_bytes(b'corrupt')
        with self.assertRaises(ValueError):
            exact_pin(self.root, 'AAA', '2026-10-01')
