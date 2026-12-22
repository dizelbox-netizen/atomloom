"""Exercise both calendars and the exclusion of changed pre-failure days."""
from copy import deepcopy
from collections import Counter,defaultdict
import gzip
import json
from pathlib import Path
import sys
import tempfile
import unittest

sys.path.insert(0,str(Path(__file__).resolve().parents[4]))
from tools.lab_queue.compact_receipts.window_guard import inactive as study
from tools.lab_queue.compact_receipts.extended import portfolio as rv

h = study.h


class Inactive(unittest.TestCase):
    def test_membership(self):
        queue = study.cohort()
        self.assertEqual(len(queue),49)
        self.assertTrue(set(queue).isdisjoint(h.jobs()))
        self.assertEqual(set(queue)|set(h.jobs()),set(h.tests()))

    def test_exclude_changes(self):
        with tempfile.TemporaryDirectory() as tmp:
            out = Path(tmp)/'study'
            study.verify(h.FOLDER/'receipts',out,h.jobs(),False)
            for name in h.FILES:
                self.assertEqual((out/name).read_bytes(),(h.FOLDER/'checkpoint-15'/name).read_bytes())
            result = json.loads((out/'results.json').read_bytes())
            self.assertEqual(result['changed'],['3952'])
            self.assertEqual(result['filters']['count'],14)

    def test_long_calendar(self):
        # Convert a previously confirmed 328-day result to the wrapper format.
        # This is a reader test only, independent of the members under study.
        n = '9289'
        job,version = rv.jobs(rv.DATA)[n]
        store = rv.DATA/'receipts'
        raw = gzip.decompress((store/(n+'.json.gz')).read_bytes())
        (record,_), = h.CHECK['saved'](raw)
        old = deepcopy(record['Result'])
        obj = dict(input=h.signature(job),output=raw.decode(),digest=h.sha(raw))
        task = job,version,old,69
        expected,tape = Counter(),defaultdict(dict)
        rows,book,_ = rv.check(store,n,job,version,expected,tape)
        with tempfile.TemporaryDirectory() as tmp:
            path = Path(tmp)/'test.gz'
            path.write_bytes(gzip.compress(h.wire(obj),mtime=0))
            totals,actual = Counter(),defaultdict(dict)
            scores,portfolio,proof = study.audit(path,n,task,totals,actual)
            self.assertEqual(proof['changed'],[])
            self.assertEqual((expected,tape),(totals,actual))
            self.assertEqual(rows,[dict(skipped=0,**score) for score in scores])
            self.assertEqual(dict(priorDays=69,changedDays=0,**book),portfolio)
            old['days'][68]['scenarios']['base']['formula']['netRub']='999'
            old['days'][69]['scenarios']['base']['formula']['netRub']='999'
            _,_,proof = study.audit(path,n,task,Counter(),defaultdict(dict))
            self.assertEqual(proof['changed'],[old['days'][68]['day']])
            for field in ('input','digest'):
                damaged = dict(obj)
                damaged[field]='0'*64
                path.write_bytes(gzip.compress(h.wire(damaged),mtime=0))
                with self.assertRaises(ValueError):
                    study.audit(path,n,task,Counter(),defaultdict(dict))


if __name__=='__main__':
    unittest.main()
