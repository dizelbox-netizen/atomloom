from pathlib import Path
import copy
import json
import sys
import unittest

sys.path.insert(0,str(Path(__file__).resolve().parent))
from status import SOURCE, describe, snapshot, timings

T = '2030-11-05T12:03:'
ZERO = T+'20+03:00'
END = T+'21+03:00'


def position(symbol='VKCO'):
    return dict(ticker=symbol,qty=10,owner='engine',entryTime='2030-11-05T11:53:20+03:00',
                avgPrice=100,held='10m',unrealPnL=23.34,price=102,internal='SENSITIVE_MARKER')


def sample():
    timing = dict(Version=1,Requested=ZERO,Admitted=T+'20.100+03:00',
        Quotes=dict(Started=T+'20.150+03:00',Finished=T+'20.150+03:00',Skipped=True),
        Account=dict(Started=T+'20.160+03:00',Finished=T+'20.210+03:00'),
        Retry=dict(Started=T+'20.185+03:00',Finished=T+'20.210+03:00',Reason='internal'))
    guard = dict(timing=timing,traceStored=True,recorded=True,decisionCaptured=True,accountRetried=True,
                 observed=1,minutes=1,priced=1,candidates=0)
    return dict(state='completed',stage='position_protection',startedAt=ZERO,finishedAt=END,labGuard=guard)


class Status(unittest.TestCase):
    def fetcher(self,cycle,first=None,second=None,trade=True,env='SANDBOX'):
        first=[position()] if first is None else first
        records=iter([first,first if second is None else second])
        def get(key):
            if key=='execution/status':
                return dict(environment=env,readOnly=True,executionAuthorized=False,sourceSHA256=SOURCE,
                            engineAvailable=True)
            if key=='agent/positions':
                return dict(positions=next(records),orders=[])
            if key=='orders':
                return dict(cycle=cycle,tradeOn=trade,marketOpen=True)
            self.fail('unexpected endpoint')
        return get

    def test_no_exposure(self):
        for state in (sample(),dict(state='waiting',stage='closed_market'),dict(state='running')):
            view=snapshot(self.fetcher(state,[]))
            self.assertEqual(view['observation'],'no_exposure')
            self.assertIsNone(view['cycle']['coveragePercent'])

    def test_legacy(self):
        for state in (dict(state='completed'),dict(state='completed',labGuard=dict(recorded=True)),
                      dict(state='waiting',stage='closed_market')):
            self.assertEqual(snapshot(self.fetcher(state))['observation'],'check_not_confirmed')

    def test_durations(self):
        view=snapshot(self.fetcher(sample()))
        self.assertEqual(view['observation'],'recorded')
        self.assertEqual(view['cycle']['timing'],dict(waitMS=100,quotesMS=0,quotesSkipped=True,
                         accountMS=50,retryMS=25,retryReason='internal'))
        self.assertIsNone(view['cycle']['coveragePercent'])
        self.assertNotIn('SENSITIVE_MARKER',json.dumps(view))
        self.assertFalse(view['executionAuthorized'])

    def test_recorded_vs_complete(self):
        for stored,captured,status in ((True,False,'partial_decision'),(True,True,'unconfirmed'),
                                        (False,True,'not_written'),(False,False,'not_written')):
            c=sample()
            c['labGuard'].update(traceStored=stored,decisionCaptured=captured,recorded=False)
            self.assertEqual(describe(c)['state'],status)

    def test_read_failure(self):
        c=sample()
        g=c['labGuard']
        g.update(gap=dict(Reason='internal',AccountRetried=True,LocalLongs=['SENSITIVE_MARKER']),
                 observed=0,priced=0,minutes=0,decisionCaptured=False)
        self.assertEqual(describe(c)['state'],'gap')
        self.assertNotIn('SENSITIVE_MARKER',json.dumps(describe(c)))
        g.update(traceStored=False,recorded=False)
        self.assertEqual(describe(c)['state'],'unstored_gap')
        g['gap']['Reason']='uncontrolled_string'
        with self.assertRaises(ValueError):
            describe(c)

    def test_counters(self):
        for field,value in (('observed',0),('minutes',2),('candidates',-1),('recorded','true'),
                            ('priced',False),('traceStored',False),('accountRetried',False),
                            ('decisionCaptured',False)):
            c=sample()
            c['labGuard'][field]=value
            with self.subTest(field=field), self.assertRaises(ValueError):
                describe(c)

    def test_timing_errors(self):
        for parent,key,value in (('Quotes','Skipped',False),('Account','Finished',ZERO),
                                 ('Retry','Reason','access'),('Retry','Finished',END),('Retry','Started',ZERO)):
            raw=sample()['labGuard']['timing']
            raw[parent][key]=value
            with self.assertRaises(ValueError):
                timings(raw,True)

    def test_holdings(self):
        first=[position(),position('OZON')]
        other=copy.deepcopy(first[::-1])
        other[1].update(price=99,held='11m')
        self.assertEqual(snapshot(self.fetcher(sample(),first,other))['observation'],'count_changed')
        other[0]['qty']=7
        with self.assertRaises(ValueError):
            snapshot(self.fetcher(sample(),first,other))
        with self.assertRaises(ValueError):
            snapshot(self.fetcher(sample(),[position(),position()]))

    def test_unknown_lifetime(self):
        for changed in (dict(entryTime=ZERO),dict(owner='agent'),dict(qty=-1)):
            p=position()
            p.update(changed)
            self.assertEqual(snapshot(self.fetcher(sample(),[p]))['observation'],'unmatched_position')

    def test_live(self):
        with self.assertRaises(ValueError):
            snapshot(self.fetcher(sample(),env='LIVE'))
        self.assertEqual(snapshot(self.fetcher(sample(),trade=False))['observation'],'engine_off')


if __name__=='__main__':
    unittest.main()
