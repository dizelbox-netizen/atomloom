"""Boundary and regression checks for the execution model and paired comparison."""
from collections import Counter
from copy import deepcopy
from hashlib import sha256
import json
from pathlib import Path
import sys
import unittest

sys.path.insert(0,str(Path(__file__).resolve().parent))
from effects import DOC,read,key,identity
from pair_prices import Market, D, MIN, local


class Checks(unittest.TestCase):
    def setUp(self):
        self.days=['2026-06-01','2026-06-02']
        self.t=local(self.days[0],'10:10')
        self.bars={}
        self.m=Market(self.days,2,'base',lambda s,d:self.bars,
                      {d:{'T':dict(Lot=10,Tick='0.05',Issue='')} for d in self.days})

    def test_limit(self):
        for flag,volume,price in (('price',200,100),('volume',199,101),('both',199,100),('no_print',0,0),('filled',200,101)):
            with self.subTest(flag):
                self.bars[(self.t+2*MIN).isoformat()]=(price,price,price,price,volume)
                ok=flag=='filled'
                signal=dict(ticker='T',opened=(self.t-MIN).isoformat(),signal=self.t.isoformat(),limit='100',kind='standard',
                            result='filled' if ok else 'expired',known=(self.t+3*MIN).isoformat() if ok else '',cause='' if ok else flag)
                self.assertEqual(self.m.attempt('T',self.t-MIN,10,signal)['reason'],flag)
                with self.assertRaises(ValueError):
                    self.m.attempt('T',self.t-MIN,10,dict(signal,cause='bad'))

    def test_parts(self):
        first=local(self.days[0],'18:39')
        last=local(self.days[1],'10:00')
        for t in (first-MIN,first,last):
            self.bars[t.isoformat()]=(100,200,50,90,200)
        def sale(t):
            return dict(Known=int((t+MIN).timestamp()),Qty=10,Price='99.90',Commission='.4995',Net='-1.9995')
        row=dict(Symbol='T',Entry='100',Shares=20,Opened=int(self.t.timestamp()),Checks=1,Dividends='0',Left=0,
                 Decision=int((first-2*MIN).timestamp()),Sales=[sale(first),sale(last)])
        self.assertEqual(self.m.position(row)[2],D('-3.999'))
        for f,value in (('Known',int(first.timestamp())),('Net','0'),('Qty',20),('Price','100'),('Commission','0')):
            with self.subTest(f),self.assertRaises(ValueError):
                wrong=deepcopy(row)
                wrong['Sales'][0][f]=value
                self.m.position(wrong)
        with self.assertRaises(ValueError):
            self.m.position(dict(row,Left=1))

    def test_pause_boundaries(self):
        from pair_audit import check_pause
        from unittest.mock import patch
        r=dict(EntryBudgetCounts={'base':{'formula':{'Retry':dict(Checks=[],Decisions=[])}}})
        rows=[dict(decision='10:10',closed='10:15',formulaClosed='10:20'),
              dict(decision='10:20',closed='10:35',formulaClosed='10:33')]
        with patch('pair_audit.ap.a.ledger.arm',return_value={'Fills':[]}):
            check_pause(r,r,'base',rows)
            for start in ('10:15','10:19'):
                with self.assertRaises(ValueError):
                    check_pause(r,r,'base',[rows[0],dict(rows[1],decision=start)])


class Receipts(unittest.TestCase):
    def test_modes(self):
        data=[json.loads((DOC/(m+'.json')).read_bytes()) for m in ('paired','formula','pause')]
        self.assertEqual(len({x['executable'] for x in data}),3)
        self.assertEqual(len({x['selection'] for x in data}),1)
        for x in data:
            self.assertEqual(x['protocol'],sha256((DOC/'PROTOCOL.md').read_bytes()).hexdigest())
            self.assertFalse(x['executionAuthorized'] or x['installed'] or x['validatedOOS'])
            self.assertEqual({y['period'] for y in x['receipts']},{'early','late'})
            for row in x['receipts']:
                self.assertEqual(row['repeat'],row['result'])
                self.assertNotEqual(row['baseline'],row['result'])
        self.assertEqual(data[2]['pause'],sha256((DOC/'PAUSE.md').read_bytes()).hexdigest())
        for k in ('early','late'):
            pins=[r for x in data for r in x['receipts'] if r['period']==k]
            self.assertEqual(len({r['baseline'] for r in pins}),1)
            self.assertEqual(len({r['result'] for r in pins}),3)

    def test_positions(self):
        p=read('paired.csv.gz')
        self.assertEqual(Counter(x['state'] for x in p),dict(none=1790,expired=232,filled=1194))
        self.assertEqual(Counter(x['reason'] for x in read('attempts.csv.gz')),
                         dict(price=1193,volume=476,both=433,no_print=6,filled=1194))
        self.assertEqual(len(read('waiting.csv')),46)
        self.assertEqual(sum(x['state']=='expired' and not int(x['sameSales']) for x in p),8)
        ix={(key(r),identity(r),r['shares']):r for r in read('formula.csv.gz')}
        exact=0
        for x in p:
            ref=ix.get((key(x),identity(x),x['shares']))
            if ref:
                self.assertEqual(x['formulaClosed'],ref['closed'])
                self.assertEqual(D(x['formulaTotal']),D(ref['total']))
                self.assertEqual(x['formulaParts'],ref['parts'])
                exact+=1
        self.assertEqual(exact,818)

    def test_following(self):
        following=read('following.csv.gz')
        self.assertEqual(len(following),len({(key(x),x['opened']) for x in following}))
        self.assertTrue(all(D(r['previousNet'])>0 and r['sold']<=r['decision']<r['formulaClosed'] for r in following))
        cases=read('comparison.csv')
        self.assertEqual(len(cases),8)
        self.assertEqual(sum(D(x['pairedBenefit'])>0 for x in cases),2)
        self.assertEqual(sum(D(x['pauseVsFormula'])>0 for x in cases),3)
        for x in cases:
            self.assertTrue(D(x['protected'])<D(x['formula'])<0 and D(x['protected'])<D(x['pause'])<0)
            self.assertTrue(D(x['pauseCostDelta'])<0 and x['passed']=='False')


if __name__=='__main__':
    unittest.main()
