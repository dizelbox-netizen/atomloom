"""Negative tests and independent checks of the fixed December sample."""
from collections import Counter
from hashlib import sha256
from io import BytesIO, StringIO
from pathlib import Path
import gzip
import json
import sys
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parent))
from clocks import SEC, DOC, profiles, account, at, ns
from measure import intersect, calculate, STEPS
from runtime import category, seconds, windows


def line(seq=1, previous=''):
    obj = dict(digest='', sequence=seq, previous=previous)
    encode = lambda: json.dumps(obj, separators=(',',':')).encode()
    obj['digest'] = sha256(encode()).hexdigest()
    return encode()+b'\n', obj['digest']


class Evidence(unittest.TestCase):
    def test_chain(self):
        a,digest = line()
        b,_ = line(2,digest)
        self.assertEqual(len(list(profiles(BytesIO(a+b)))),2)
        for invalid in (a+a, b, a+line(2)[0], a[:-1], a.replace(b'"sequence":1',b'"sequence":2'), a+b[:-1]):
            with self.assertRaises(ValueError):
                list(profiles(BytesIO(invalid)))

    def test_profile_binding(self):
        t = '2026-12-15T09:51:00.000000008+03:00'
        a = dict(StartedAt=t, CompletedAt=t, Snapshot=dict(retrievedAt=t))
        d = dict(Account=a, DecisionAt=t, RiskReceivedAt=t, ConsumedAt=t)
        raw = json.dumps(d)
        i = dict(CycleInputsID=sha256(raw.encode()).hexdigest(), At=t)
        e = dict(CodeID='v', Input=i, Digest='sample')
        r = dict(Envelope=e, Session='test', Cycle='mock', CodeID='v', At=t)
        p = dict(codeID='v', session='test', cycle='mock', at=t, decisionDigest='sample',
                 cycleObservation=raw, profile='', profileID='', issue='parameter_capture_unavailable')
        self.assertEqual(account(r,p)[1]['snapshot'],ns(t))
        for k,v in (('cycle','other'),('session','other'),('decisionDigest','changed'),('at',t.replace('008','009')),
                    ('issue',''),('codeID','w'),('cycleObservation',raw+' ')):
            with self.subTest(key=k), self.assertRaises(ValueError):
                account(r,{**p,k:v})

    def test_runtime_clock(self):
        start = at('2026-12-14T23:59:59.400+03:00')
        observed = list(seconds(StringIO('\x1b[32m23:59:59 first\n00:00:02 second\n'),start))
        self.assertEqual(observed[1][0]-observed[0][0],3*SEC)
        for data in ('23:59:59 a\n23:59:58 b\n', '10:03:00 a\n', 'no clock\n'):
            with self.assertRaises(ValueError):
                list(seconds(StringIO(data),start))

    def test_allowlist(self):
        prefix = '[engine] состояние счёта не подтверждено: '
        self.assertEqual(category(prefix+'rpc error: code = Internal desc = mock'),'accountInternal')
        self.assertEqual(category(prefix+'context deadline exceeded'),'accountDeadline')
        self.assertEqual(category('[ai2] '+prefix+'context deadline exceeded'),'ai2')
        self.assertEqual(category('untrusted '+prefix+'rpc error: code = Internal'),'other')
        self.assertEqual(category(prefix+'Internal'),'accountOther')

    def test_edges(self):
        spans = [(1,5,'recorded'), (5,8,'tail'), (8,20,'submission'), (20,21,'recorded')]
        self.assertEqual(+intersect(spans,5,20),Counter(tail=3,submission=12))
        self.assertEqual(+intersect(spans,8,9),Counter(submission=1))
        for invalid in (spans, spans[1:], [(3,8,'tail'),(7,20,'submission')],[(3,4,'tail')]):
            with self.assertRaises(ValueError):
                intersect(invalid,4,20)


class Sample(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.doc = json.loads(gzip.decompress((DOC/'clocks.json.gz').read_bytes()))
        cls.live = json.loads((DOC/'runtime.json').read_bytes())
        cls.rows, cls.totals = calculate()

    def test_held(self):
        rows = [c for p in self.doc['positions'] for c in p['cycles']]
        verified = [c for c in rows if 'index' in c]
        self.assertEqual(len(verified),5434)
        self.assertEqual(sum(c['brokerMark'] and c['persisted'] for c in verified),5434)
        self.assertEqual(sum(c['markTime'] for c in verified),0)
        self.assertEqual(sum(c['quote'] for c in verified),3118)
        self.assertEqual(sum(c['quoteOk'] for c in verified),1431)
        self.assertEqual(Counter(c['issue'] for c in rows),
                         Counter({'':5382,'parameter_capture_unavailable':52,'decision_capture_unavailable':2}))
        self.assertEqual(self.doc['counts']['unfinished'],0)

    def test_coverage(self):
        self.assertEqual([self.totals[k]['windows'] for k in ('all','loss','win','magn2','lossAfter')],
                         [173,128,45,88,2])
        self.assertEqual(Counter(r['group'] for r in self.rows),Counter(
            between_only=81,mixed=69,account_error=16,restart=2,between_runs=1,capture_error=2,submission=2))
        self.assertEqual(sum(r['eligibleNs'] for r in self.rows),170*60*SEC+29910586000+7981159000)
        self.assertEqual(sum(bool(r['records']) for r in self.live),160)

    def test_intervals_against_direct_edges(self):
        for g,row in zip(windows(),self.rows,strict=True):
            start,stop = g['start'],g['stop']
            self.assertEqual(sum(row[k+'Ns'] for k in STEPS),stop-start)
            clocks = self.doc['positions'][row['index']-1]['cycles']
            def overlap(a,b):
                return max(0,min(b,stop)-max(a,start))
            self.assertEqual(row['readingNs'],sum(overlap(c['read'],c['ready']) for c in clocks if 'index' in c))
            self.assertEqual(row['submissionNs'],sum(overlap(c['order'][0][1],c['order'][1][1])
                                                      for c in clocks if 'order' in c))
            self.assertEqual(row['betweenNs'],sum(overlap(a['cycle_end'],b.get('read',b['decision']))
                                                   for a,b in zip(clocks,clocks[1:]) if b['relation']=='same'))
            self.assertFalse(any(overlap(c['after_rebalance'],c['execution_candidates'])
                                 for c in clocks if 'index' in c))

    def test_issues(self):
        failures = [r for r in self.rows if r['accountInternal']]
        self.assertEqual({r['index'] for r in failures},{2})
        self.assertEqual((len(failures),sum(r['accountInternal'] for r in failures)),(15,18))
        self.assertEqual([r['index'] for r in self.rows if r['lotMismatch']],[2,19])
        self.assertEqual([(r['ticker'],r['candle'][11:16],r['group']) for r in self.rows if r['index']>=13 and r['loss']],
                         [('VKCO','13:57','account_error'),('OZON','17:26','capture_error')])

    def test_partial_cycle(self):
        partial = [c for p in self.doc['positions'] for c in p['cycles'] if 'index' not in c]
        self.assertEqual(len(partial),2)
        for c in partial:
            self.assertLess(c['decision'],c['after_rebalance'])
            self.assertLess(c['after_rebalance'],c['execution_candidates'])
            self.assertLess(c['execution_candidates'],c['cycle_end'])
            self.assertNotIn('order',c)


if __name__ == '__main__':
    unittest.main()
