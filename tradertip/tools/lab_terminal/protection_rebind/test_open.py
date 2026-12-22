"""The open book must survive annotation, while real changes abort the read."""
from copy import deepcopy
from datetime import timedelta
import json
from pathlib import Path
from runpy import run_path
import unittest

source=run_path(str(Path(__file__).with_name('open_snapshot.py')))
stamp=source['at']('2026-12-21T12:00:00+03:00')


def time(delta):
    return (stamp+timedelta(seconds=delta)).isoformat()


def analyze(book,*_):
    if len(book)>1:
        raise ValueError('ambiguous positions')
    for p in book:
        p.update(cycles=[],orders=[],issues={})
    return dict(counts={'cycles':len(book)},excludedMultiEvent=0,rows=[{'issues':{}} for _ in book])


class Open(unittest.TestCase):
    def setUp(self):
        self.pos=dict(ticker='SBER',qty=3,avgPrice=100,entryTime=time(-180),owner='engine')
        self.agent=dict(positions=[self.pos],time=time(-2),orders=[])
        self.scan=dict(state='waiting',basis='bid',checkedAt=time(-4),price=99,current=-.01,
                       peakPrice=100,peak=0,shadow=False,recovery=dict(state='warming',minute=time(-60)))
        self.ref=dict(reference='PRIVATE_TEST',validUntil=time(13),protection=dict(state='formula',profitLock=self.scan))
        self.port=dict(sandbox=True,live=True,positions=[dict(ticker='SBER',qty=3,avgPrice=100)],
                       positionReferences={'SBER':self.ref},validUntil=time(13),retrievedAt=time(-2))
        self.orders=dict(cycle=dict(state='completed',startedAt=time(-6),finishedAt=time(-3)),
                         pending=[],marketOpen=True,tradeOn=True,manual=False,decisionAudit={'state':'recording','missedCycles':0})
        self.routes={'execution/status':dict(readOnly=True,executionAuthorized=False,environment='SANDBOX',manual=False,
                     engineAvailable=True,sourceSHA256=source['rv']['SOURCE'],truncated=False,restrictions=[],totalRestrictions=0),
                     'agent/positions':self.agent,'orders':self.orders,'portfolio?poll=1':self.port,
                     'analytics/trades':[],'analytics?group=strategy':dict(trades=[],summary=dict(count=0,total=0))}

    def snapshot(self,read=None):
        return source['snapshot'](read or (lambda k:deepcopy(self.routes[k])),lambda:stamp,analyze)

    def test_annotation(self):
        obj=self.snapshot()
        self.assertEqual(obj['positions'][0]['observation'],'same_cycle_scan')
        self.assertEqual(obj['positions'][0]['recovery'],'warming')
        self.assertIsNone(obj['coveragePercent'])
        self.assertFalse(obj['executionAuthorized'])
        self.assertNotIn('PRIVATE_TEST',json.dumps(obj))
        self.assertEqual(obj['history']['counts']['cycles'],1)

    def test_concurrent_holdings(self):
        self.agent['positions'].append(dict(self.pos,ticker='MAGN'))
        self.port['positions'].append(dict(self.port['positions'][0],ticker='MAGN'))
        r=self.snapshot()
        self.assertEqual(r['history']['counts']['cycles'],2)
        self.assertEqual(r['positions'][0]['observation'],'unconfirmed')

    def test_changed_while_reading(self):
        for field,value in [('qty',2),('entryTime',time(-60)),('avgPrice',101),('owner','other')]:
            calls=[]
            def fetch(k):
                x=deepcopy(self.routes[k])
                if k=='agent/positions':
                    calls.append(k)
                    if len(calls)==3:
                        x['positions'][0][field]=value
                return x
            with self.subTest(field=field),self.assertRaises(ValueError):
                self.snapshot(fetch)

    def test_not_same_cycle(self):
        for state in ['running','waiting']:
            self.orders['cycle']['state']=state
            self.assertEqual(self.snapshot()['positions'][0]['observation'],'prior_scan')
        self.orders['cycle']['state']='completed'
        for delta,state in [(-7,'prior_scan'),(-181,'unconfirmed'),(5,'unconfirmed')]:
            self.scan['checkedAt']=time(delta)
            self.assertEqual(self.snapshot()['positions'][0]['observation'],state)

    def test_expired_and_unsupported(self):
        self.scan['current']=.05
        self.assertNotIn('price',self.snapshot()['positions'][0])
        self.ref['reference']=''
        self.assertEqual(self.snapshot()['positions'][0]['observation'],'unconfirmed')
        self.port['validUntil']=time(-1)
        with self.assertRaises(ValueError):
            self.snapshot()

    def test_empty(self):
        self.agent['positions']=[]
        self.port['positions']=[]
        r=self.snapshot()
        self.assertEqual(r['positions'],[])
        self.assertIsNone(r['coveragePercent'])


if __name__=='__main__':
    unittest.main()
