from contextlib import closing
import gzip,json,sqlite3,unittest
from tools.lab_queue.compact_receipts import store as s

def sample(key='a',symbol='OZON'):
    def raw(**obj):return json.dumps(obj,separators=(',',':')).encode()
    common=dict(ticker=symbol,ideaID='idea',strategyVersionSHA256='v',executionAuthorized=False,validatedOOS=False)
    doc=raw(id='doc'+key,policy=dict(days=['2026-07-25'],execution={'allowShort':False}),inventory=[{'day':'2026-07-25'}],
            implementationSHA256='revision',**common)
    receipt=raw(trialID=key,protocolSHA256=s.sha(doc),days=[{'day':'2026-07-25'}],
        totals={'double-cost-delay':{'formula':{'closed':0}}},**common)
    chart=b'{"ticker":"OZON","days":[{"day":"2026-07-25","prices":[-0,3.1e-8],"fills":{"base":null},"missing":"gap"}]}'
    return (key,'idea','v',symbol,s.sha(receipt),receipt,'doc'+key,s.sha(doc),doc,'today',s.sha(chart),gzip.compress(chart,mtime=0))

class ArchiveTest(unittest.TestCase):
    def test_dedup_and_roundtrip(self):
        with closing(s.memory())as db:
            for k in ['a','b']:s.add(db,sample(k))
            self.assertEqual(db.execute('SELECT count(*) FROM grids').fetchone(),(1,))
            self.assertEqual(db.execute('SELECT count(*) FROM inventory').fetchone(),(1,))
            self.assertEqual(db.execute('SELECT chart FROM factory_minute_chart').fetchall(),[(gzip.decompress(sample()[-1]),)]*2)
            self.assertEqual(db.execute(s.DETAIL+' ORDER BY r.trial').fetchall(),db.execute('SELECT * FROM detail ORDER BY trial').fetchall())
            self.assertEqual(db.execute(s.CATALOG+' ORDER BY trial').fetchall(),db.execute('SELECT * FROM catalog ORDER BY trial').fetchall())
    def test_fail_closed(self):
        for table,col,sql in [('reports','body','SELECT receipt FROM factory_minute_screen'),
          ('inventory','payload','SELECT document FROM specification'),('grids','payload','SELECT chart FROM factory_minute_chart'),
          ('charts','delta','SELECT chart FROM factory_minute_chart')]:
            with self.subTest(table=table),closing(s.memory())as db:
                s.add(db,sample())
                db.execute('UPDATE '+table+' SET '+col+'=?',(s.pack(b'changed'),))
                with self.assertRaises(sqlite3.OperationalError):db.execute(sql).fetchall()
    def test_rollback_partial_insert(self):
        with closing(s.memory())as db:
            db.execute('BEGIN')
            s.add(db,sample())
            with self.assertRaises(ValueError):s.add(db,sample('b')[:-1]+(b'broken',))
            for table in ['reports','docs','trial','charts','detail','catalog','inventory','grids']:
                self.assertEqual(db.execute('SELECT count(*) FROM '+table).fetchone(),(1,))
            db.rollback()
            self.assertEqual(db.execute('SELECT count(*) FROM trial').fetchone(),(0,))
    def test_malformed(self):
        one=s.pack(b'xyz')
        for blob in (one[:-1],one+one,one+b'x',s.pack(b'too long')):
            with self.assertRaises(ValueError):s.unpack(blob,3)
        self.assertEqual(s.unpack(one,3),b'xyz')
    def test_reject_foreign_and_missing(self):
        with closing(s.memory())as db:
            with self.assertRaises(ValueError):s.add(db,sample(symbol='OTHER'))
            s.add(db,sample())
            db.execute('PRAGMA foreign_keys=OFF')
            db.execute('DELETE FROM inventory')
            with self.assertRaises(sqlite3.OperationalError):db.execute('SELECT document FROM specification').fetchone()
    def test_sql_lookup_does_not_expand_other_rows(self):
        with closing(s.memory())as db:
            for i in range(4):s.add(db,sample(str(i)))
            count=[]
            def spy(*values):
                count.append(True);return s.chart(*values)
            db.create_function('tt_chart',4,spy)
            result=db.execute("SELECT c.chart FROM factory_minute_screen r LEFT JOIN factory_minute_chart c ON r.trial=c.trial WHERE r.trial='1'").fetchall()
            self.assertEqual(len(result),1)
            self.assertEqual(len(count),1)
