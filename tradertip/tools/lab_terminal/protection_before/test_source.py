"""Boundary tests independent of broker access and the frozen ledgers."""
from datetime import datetime, timedelta
from pathlib import Path
import sys
import unittest

sys.path.insert(0,str(Path(__file__).resolve().parent))
from source import measure


class Receipt(unittest.TestCase):
    def setUp(self):
        start=datetime.fromisoformat('2026-12-14T10:00:00+03:00')
        stamp=lambda n:(start+timedelta(minutes=n)).isoformat()
        self.bars=[dict(Begin=stamp(5*i),Open=100,High=101,Low=100,Close=100,Volume=1) for i in range(20)]
        self.bars[-1]['Close']=101
        self.h=dict(Status='NORMALIZED',Ticker='T',ReceivedAt=stamp(101),Through=stamp(100),RequestedAt=stamp(100))
        self.d=dict(market=dict(barBegin=stamp(95),observedAt=stamp(101)),at=stamp(102),referencePrice=101,trendOK=True)

    def test_matching_snapshot(self):
        self.assertEqual(measure(1,self.d,self.h,self.bars)['trendOK'],1)

    def test_reversed_clock(self):
        self.d['at']=self.h['Through']
        with self.assertRaises(ValueError):
            measure(1,self.d,self.h,self.bars)

    def test_wrong_flag(self):
        with self.assertRaises(ValueError):
            measure(1,dict(self.d,trendOK=False),self.h,self.bars)

    def test_duplicate(self):
        with self.assertRaises(ValueError):
            measure(1,self.d,self.h,self.bars[:8]+self.bars[7:])

    def test_missing_bar(self):
        with self.assertRaises(ValueError):
            measure(1,self.d,self.h,self.bars[1:])


if __name__=='__main__':
    unittest.main()
