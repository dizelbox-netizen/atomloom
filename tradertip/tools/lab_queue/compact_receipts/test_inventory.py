"""Unit checks for wire identity and fail-closed batch recovery."""
from contextlib import closing
from pathlib import Path
import json
import sqlite3
import sys
import unittest

sys.path.insert(0,str(Path(__file__).resolve().parents[3]))
from tools.lab_queue.compact_receipts import inventory_schema as inv

DAY_A = b'{"day":"2026-11-11","available":true}'
DAY_B = b'{"day":"2026-11-12","available":true}'
ARRAY = b'['+DAY_A+b','+DAY_B+b']'
PIN = inv.sha(ARRAY)


class TestInventory(unittest.TestCase):
    def test_order_and_utf8(self):
        for doc in (b'{"inventory":'+ARRAY+b',"k":1}',b'{"k":1,"inventory":'+ARRAY+b'}',
                    '{"name":"₽","inventory":'.encode()+ARRAY+b',"policy":{}}'):
            short,raw,days = inv.separate(doc,PIN)
            self.assertEqual(days,[DAY_A,DAY_B])
            self.assertEqual(doc,short.replace(inv.wire(inv.MARK+PIN),raw))

    def test_reject_ambiguous_data(self):
        for bad in (b'{"inventory":'+ARRAY+b',"inventory":[]}',
                    b'{"other":'+ARRAY+b',"inventory":'+ARRAY+b'}',
                    b'{"inventory":'+ARRAY+b',"k":'+inv.wire(inv.MARK+PIN)+b'}',
                    b'{"inventory":{},"x":'+ARRAY+b'}',
                    b'{"inventory":[]}',b'{"inventory":[{"day":1,"day":2}]}'):
            with self.assertRaises(ValueError):
                inv.separate(bad,PIN)
        with self.assertRaises(ValueError):
            inv.separate(b'{"inventory":'+ARRAY+b'}','0'*64)

    def database(self):
        db=sqlite3.connect(':memory:',isolation_level=None)
        db.executescript("""CREATE TABLE specification(id TEXT PRIMARY KEY,sha256 TEXT,document BLOB,
            registered_at TEXT,trial_budget INTEGER,status TEXT);
            CREATE TABLE trial(specification TEXT,data_sha256 TEXT);"""+inv.DDL)
        db.execute('BEGIN IMMEDIATE')
        dictionary=inv.Dictionary(db)
        for key in ('x','y'):
            doc=b'{"id":"'+key.encode()+b'","inventory":'+ARRAY+b'}'
            short,raw,days=inv.separate(doc,PIN)
            dictionary.insert(PIN,raw,days)
            db.execute("INSERT INTO specification VALUES(?,?,?,'',1,'')",(key,inv.sha(doc),short))
            db.execute('INSERT INTO trial VALUES(?,?)',(key,PIN))
        db.commit()
        return db

    def test_ordered_days_and_missing_list(self):
        with closing(self.database()) as db:
            self.assertEqual(db.execute('SELECT count(*) FROM minute_day').fetchone(),(2,))
            self.assertEqual(db.execute('SELECT count(*) FROM minute_inventory').fetchone(),(1,))
            self.assertEqual(json.loads(inv.read_full(db,'x')[0])['inventory'],json.loads(ARRAY))
            for change in ("UPDATE minute_inventory SET keys_json='[2,1]'",
                           "UPDATE minute_inventory SET keys_json='[1,1]'",
                           "UPDATE minute_inventory SET keys_json='[1,3]'",
                           "UPDATE minute_inventory SET keys_json='[1,2.0]'",
                           "DELETE FROM minute_inventory"):
                db.execute('BEGIN IMMEDIATE')
                db.execute(change)
                with self.assertRaises(ValueError):
                    inv.read_full(db,'x')
                db.rollback()

    def test_atomic_restore(self):
        with closing(self.database()) as db:
            with self.assertRaises(ValueError):
                inv.restore_batch(db,['x'])
            db.execute('BEGIN IMMEDIATE')
            before=db.execute('SELECT document FROM specification ORDER BY id').fetchall()
            with self.assertRaises(ValueError):
                inv.restore_batch(db,['x','x'])
            self.assertEqual(db.execute('SELECT document FROM specification ORDER BY id').fetchall(),before)
            inv.restore_batch(db,['x','y'])
            db.commit()
            for key,doc in db.execute('SELECT id,document FROM specification'):
                self.assertEqual(doc,inv.read_full(db,key)[0])
                self.assertEqual(json.loads(doc)['inventory'],json.loads(ARRAY))


if __name__=='__main__':
    unittest.main()
