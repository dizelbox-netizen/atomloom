"""Adversarial storage fixtures for Lab charts. In-memory SQLite only."""
import gzip
import hashlib
import sqlite3
import unittest
from .chart_storage import MAX_BYTES, TAG, chart_bytes, restore_gzip


def sha(data):
    return hashlib.sha256(data).hexdigest()


class ChartStorage(unittest.TestCase):
    def setUp(self):
        self.db = sqlite3.connect(':memory:')
        self.addCleanup(self.db.close)
        self.db.executescript("""
            CREATE TABLE trial(id TEXT PRIMARY KEY, result_sha256 TEXT);
            CREATE TABLE factory_minute_screen(trial TEXT PRIMARY KEY, sha256 TEXT);
            CREATE TABLE factory_minute_prices(sha256 TEXT PRIMARY KEY, payload BLOB);
            CREATE TABLE factory_minute_chart(trial TEXT PRIMARY KEY, chart BLOB, sha256 TEXT, result_sha256 TEXT);
        """)
        self.grid = (b'{"ticker":"SBER","days":[{"day":"2026-08-03","prices":[0.000001,1e-7,100.000,-0]},'
                     b'{"day":"2026-08-04","missing":true}]}')
        trades = b'{"base":[{"minute":605,"price":1.02e+8,"shares":2}]}'
        self.delta = b'[null,' + trades + b']'
        self.raw = self.grid.replace(b',"missing":', b',"fills":' + trades + b',"missing":')
        self.pin = sha(self.raw)
        self.db.execute('INSERT INTO factory_minute_prices VALUES(?,?)', (sha(self.grid), gzip.compress(self.grid)))
        for t in ('first', 'second'):
            self.db.execute('INSERT INTO trial VALUES(?,?)', (t, t))
            self.db.execute('INSERT INTO factory_minute_screen VALUES(?,?)', (t, t))
            self.db.execute('INSERT INTO factory_minute_chart VALUES(?,?,?,?)', (t, self.link(), self.pin, t))
        self.db.commit()

    def link(self, delta=None):
        delta = self.delta if delta is None else delta
        return TAG + (sha(self.grid) + sha(delta)).encode() + gzip.compress(delta, mtime=0)

    def test_byte_identity(self):
        for blob in (self.raw, gzip.compress(self.raw), self.link()):
            self.assertEqual(chart_bytes(self.db, blob, self.pin), self.raw)
            with self.assertRaises(ValueError):
                chart_bytes(self.db, blob, '0' * 64)

    def test_missing_or_corrupt_grid(self):
        for sql in ("UPDATE factory_minute_prices SET payload=X'01'", "DELETE FROM factory_minute_prices"):
            self.db.execute(sql)
            with self.assertRaises(ValueError):
                chart_bytes(self.db, self.link(), self.pin)

    def test_calendar_and_delta(self):
        for blob in (self.link(b'[null]'), self.link(b'[null,null,null]'), self.link(b'[{},null]'),
                     self.link(b'[null,5]'), self.link()[:-1], TAG, self.link() + b'x'):
            with self.assertRaises(ValueError):
                chart_bytes(self.db, blob, self.pin)

    def test_compression_limits(self):
        extra = b'a' * (MAX_BYTES + 1)
        for blob in (gzip.compress(extra), gzip.compress(self.raw) + gzip.compress(b''), extra):
            with self.assertRaises(ValueError):
                chart_bytes(self.db, blob, self.pin)

    def test_verify_receipts_and_rollback_all(self):
        with self.assertRaises(ValueError):
            restore_gzip(self.db, ['first'])
        for sql in ("UPDATE trial SET result_sha256='other' WHERE id='second'",
                    "UPDATE factory_minute_screen SET sha256='other' WHERE trial='second'",
                    "UPDATE factory_minute_chart SET chart=X'00' WHERE trial='second'"):
            self.db.execute(sql)
            with self.assertRaises(ValueError):
                restore_gzip(self.db, ['first','second'])
            self.assertEqual(self.db.execute("SELECT chart FROM factory_minute_chart WHERE trial='first'").fetchone()[0], self.link())
            self.db.rollback()

    def test_retry(self):
        self.db.execute('BEGIN IMMEDIATE')
        self.assertEqual(restore_gzip(self.db, ['first','second']), 2)
        self.assertEqual(restore_gzip(self.db, ['first','second']), 0)
        self.db.commit()
        for row in self.db.execute('SELECT chart FROM factory_minute_chart'):
            self.assertEqual(gzip.decompress(row[0]), self.raw)
        self.assertEqual(self.db.execute('SELECT COUNT(*) FROM factory_minute_prices').fetchone()[0], 1)

