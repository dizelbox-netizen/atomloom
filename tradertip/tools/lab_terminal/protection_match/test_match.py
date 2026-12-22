from pathlib import Path
from fractions import Fraction as Q
from copy import deepcopy
import gzip,json,sys,unittest
sys.path.insert(0,str(Path(__file__).resolve().parent))
import analyze as a
from datetime import timedelta
from snapshot import START,END,group


def trade(q,profit,closed=True):
    return dict(shares=q,net=Q(profit),closed=closed)


class Attribution(unittest.TestCase):
    def test_equal_size(self):
        self.assertEqual(a.split(trade(8,-6),trade(8,4)),(8,10,0,0,0))

    def test_quantity_only(self):
        self.assertEqual(a.split(trade(8,-6),trade(4,-3)),(4,0,3,0,0))

    def test_partial_average(self):
        self.assertEqual(a.split(trade(3,1),trade(5,-2)),(3,Q(-11,5),Q(-4,5),0,0))

    def test_change_in_membership(self):
        self.assertEqual(a.split(trade(4,-3),None),(0,0,0,0,3))
        self.assertEqual(a.split(None,trade(5,2)),(0,0,0,2,0))

    def test_unclosed(self):
        self.assertEqual(a.split(trade(3,1,False),trade(2,4)),(0,0,0,4,0))
        self.assertEqual(a.split(trade(3,1),trade(2,4,False)),(0,0,0,0,-1))

    def test_reversed_order(self):
        for n in range(1,15):
            for m in range(1,15):
                x,y=trade(n,n-7),trade(m,5-m)
                q,p,s,b,r=a.split(x,y)
                self.assertEqual(p+s+b+r,y['net']-x['net'])
                self.assertEqual(a.split(y,x),(q,-p,-s,-r,-b))


class Week(unittest.TestCase):
    def test_midnight(self):
        dt=timedelta(microseconds=1)
        for x,y,expected in [(START-dt,START,'before'),(START,END-dt,'week'),(END-dt,END,'carried'),
                             (END,END,'new'),(END,END+dt,'new')]:
            self.assertEqual(group(x,y,END+dt),expected)

    def test_invalid(self):
        dt=timedelta(microseconds=1)
        for x,y in [(END,END-dt),(START,END+2*dt)]:
            self.assertRaises((RuntimeError,AssertionError,ValueError),group,x,y,END+dt)


class Inputs(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        d=json.loads(gzip.decompress((a.EV/'protection-match-2026-12-21/replay.json.gz').read_bytes()))
        cls.roster=set(map(tuple,d['roster']))
        cls.original=d['runs'][0]

    def test_corruption(self):
        for field,value in [('CommissionRub','-1'),('MinuteVolume',0),('KnownAt','2026-12-18T13:00:00+03:00'),
                            ('strategyID','-1'),('Price','0'),('Entry',False),('RealizedNetRub','1')]:
            with self.subTest(field=field):
                run=deepcopy(self.original)
                run['fills'][0][field]=value
                self.assertRaises(ValueError,a.ledger,run,self.roster)


if __name__=='__main__':
    unittest.main()
