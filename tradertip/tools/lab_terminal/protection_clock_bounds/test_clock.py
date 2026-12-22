import sys
import unittest
from datetime import timedelta
from decimal import Decimal as D
from pathlib import Path

sys.path.insert(0,str(Path(__file__).resolve().parent))
from clocked import MIN, at, intersection, ns, replay, target


class ClockTest(unittest.TestCase):
    def test_nanosecond_boundary(self):
        stamp='2026-12-15T15:53:00'
        t=ns(stamp+'+03:00')
        for lag in (2,5):
            expected=t+MIN*lag
            self.assertEqual(target(t-1,lag),expected)
            self.assertEqual(target(t,lag),expected)
            self.assertEqual(target(ns(stamp+'.000000001+03:00'),lag),expected+MIN)
            self.assertEqual(target(t+MIN-1,lag),expected+MIN)

    def test_endpoints(self):
        sections=[dict(From=15,To=30,State='eligible')]
        for span,want in [((0,15),(15,15)),((29,30),(29,29)),((30,33),None),((10,14),None)]:
            self.assertEqual(intersection(10,30,sections,[span],False),want)
        self.assertIsNone(intersection(10,30,sections,[(17,19)],True))
        sections[0]['From']=10
        self.assertEqual(intersection(10,30,sections,[(9,16),(17,19)],False),(10,16))
        self.assertEqual(intersection(10,30,sections,[(9,16),(17,19)],True),(17,19))
        self.assertIsNone(intersection(10,30,sections,[(11,30)],True))

    def sample(self,offset,clock,cut,bar,signals=(0,3,4,5,6),start='2026-12-15T15:53:00+03:00'):
        begin=at(start)
        stamp=lambda n:(begin+timedelta(minutes=n)).isoformat()
        t=dict(tick='.01',qty=5,paid='500',net='-8',index=1)
        seq=[(stamp(n),'101','100',100) for n in range(7)]
        spans={(1,ns(s)):(ns(s)+offset,ns(s)+offset+5) for s,*_ in seq}
        points={i:dict(Current='profitLock') for i in signals}
        tape={at(stamp(k)):(D(v),0,0,100) for k,v in bar.items()}
        return replay(t,seq,tape,points,spans,ns(stamp(0))+cut,'Current',2,clock,False)

    def test_delay_locks_later_decision(self):
        bars={2:101,3:99,6:101,7:101}
        observed,_=self.sample(1,'first',10*MIN,bars)
        self.assertEqual([(x['signal'][11:16],x['state']) for x in observed],[('15:53','price'),('15:57','possible')])
        earlier,_=self.sample(1,'bar',10*MIN,bars)
        self.assertEqual([x['state'] for x in earlier],['possible'])

    def test_cutoff(self):
        for cut,why in [(4*MIN,'possible'),(4*MIN-1,'unfinished')]:
            result,net=self.sample(1,'first',cut,{3:101},(0,))
            self.assertEqual(result[0]['state'],why)
            # 101 less spread and slippage, rounded down to a cent, is 100.89.
            if why=='possible':
                self.assertEqual(result[0]['price'],D('100.89'))
            self.assertEqual(net,D('3.947775') if why=='possible' else D('-8'))
        self.assertEqual(self.sample(1,'first',1,{3:101})[0],[])
        self.assertEqual(self.sample(1,'last',3,{3:101})[0][0]['offsetNs'],2)

    def test_no_postponement(self):
        for start,bars in [('2026-12-14T23:59:00+03:00',{3:101}),('2026-12-15T15:53:00+03:00',{4:101})]:
            result,net=self.sample(1,'first',10*MIN,bars,(0,),start)
            self.assertEqual(result[0]['state'],'missing')
            self.assertEqual(net,-8)


if __name__=='__main__':
    unittest.main()
