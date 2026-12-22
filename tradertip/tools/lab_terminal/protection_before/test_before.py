"""Boundary tests independent of broker access and the frozen ledgers."""
from datetime import datetime, timedelta
from pathlib import Path
import sys
import unittest

sys.path.insert(0,str(Path(__file__).resolve().parent))
from review import trend, compare


class Trend(unittest.TestCase):
    def setUp(self):
        self.t = datetime.fromisoformat('2026-02-10T10:00:00+03:00')
        self.m = timedelta(minutes=1)
        self.candles = {(self.t+i*self.m).isoformat():(100,100,100,100,1) for i in range(-40,120)}

    def state(self, minute=100):
        return trend(self.candles,self.t+minute*self.m)

    def put(self,i,price,volume=1):
        self.candles[(self.t+i*self.m).isoformat()] = (price,price,price,price,volume)

    def test_short_even_with_prior_session(self):
        self.assertEqual(self.state(99),'insufficient')

    def test_equal_is_not_above(self):
        self.assertEqual(self.state(),'not_above')

    def test_not_closed(self):
        self.put(99,101)
        for i in range(100,105):
            self.put(i,80)
        self.assertEqual(self.state(),'above')
        self.assertEqual(self.state(104),'above')
        self.assertEqual(self.state(105),'not_above')

    def test_volume(self):
        for i in range(5,10):
            self.put(i,1,0)
        self.assertEqual(self.state(),'insufficient')
        self.put(103,102)
        self.put(104,1,0)
        self.assertEqual(self.state(105),'above')

    def test_cash(self):
        a=dict(mode='baseline',period='late',delay=5,cost='base',net='-2',entries=3,drawdownPct='2')
        b=dict(a,mode='trend',blocked=2,entries=1,net='-7',closedRub='-7',withoutFiveDays='-7',closed=1,residualShares=0)
        old=[dict(ticker='T',strategy=1,at=i,state='not_above' if i<2 else 'above',originalNet=v)
             for i,v in enumerate(['-10','4','4'])]
        out=compare(a,b,old,old[2:])
        self.assertEqual((out['fixedNet'],out['sharedChange'],out['sameChoice'],out['passed']),(4,-5,1,False))
        with self.assertRaises(ValueError):
            compare(a,b,old,old[:1])


if __name__=='__main__':
    unittest.main()
