"""Tests for order lifetime and evidence boundaries in the offline replay."""
import sys
import unittest
from pathlib import Path
sys.path.insert(0,str(Path(__file__).resolve().parent))
from analyze import attempt, op, at, M, D


class Replay(unittest.TestCase):
    def setUp(self):
        self.start=at('2026-12-16T10:00:00+03:00')
        self.t=dict(index=1,ticker='TEST',tick='.05',net='-0.100',paid='100',sold='100',
                    qty=1,closed=(self.start+20*M).isoformat())

    def run_case(self,opens,signals,cut=20,again=True,delay=2):
        def tm(k):
            return self.start+k*M
        tape={tm(i):(D(px),D(px),D(px),qty) for i,(px,qty) in opens.items()}
        seq=[(tm(i).isoformat(),'100','100',5) for i in range(15)]
        _,_,e=op.evaluate(self.t,seq,tape,False,dict(index=1,ticker='TEST',overlap=[],minutes=len(seq)))
        points={n:dict(Current=kind,Weak=True) for n,kind in signals.items()}
        _,orders=attempt(e,points,'Weak',delay,again,tm(cut))
        return [(o['i'],o['kind'],o['state']) for o in orders]

    def test_volume_and_price(self):
        for px,v,flag in [(100,20,'possible'),(100,19,'volume'),(99,20,'price'),(99,19,'both')]:
            self.assertEqual(self.run_case({2:(px,v)},{0:''}),[(0,'Weak',flag)])

    def test_retry_and_priority(self):
        opens={2:(99,20),4:(101,20),5:(100,20),8:(100,20)}
        hits={0:'',2:'',3:'profitLock',6:''}
        first=[(0,'Weak','price')]
        self.assertEqual(self.run_case(opens,hits),first+[(3,'profitLock','possible')])
        self.assertEqual(self.run_case(opens,hits,again=False),first)
        self.assertEqual(self.run_case(opens,{0:'',2:''}),first)

    def test_expiry(self):
        self.assertEqual(self.run_case({3:(100,20)},{0:''}),[(0,'Weak','missing')])
        self.assertEqual(self.run_case({5:(100,20)},{0:''},delay=5,cut=5),[(0,'Weak','unfinished')])
        self.assertEqual(self.run_case({5:(100,20)},{0:''},delay=5,cut=6),[(0,'Weak','possible')])
        self.assertEqual(self.run_case({5:(100,20)},{3:''},cut=3),[])

    def test_overnight(self):
        self.start=at('2026-12-16T23:59:00+03:00')
        self.t['closed']=(self.start+20*M).isoformat()
        self.assertEqual(self.run_case({2:(100,20)},{0:''}),[(0,'Weak','missing')])


if __name__=='__main__':
    unittest.main()
