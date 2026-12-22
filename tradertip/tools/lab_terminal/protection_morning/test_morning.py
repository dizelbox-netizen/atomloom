from datetime import datetime, timedelta
from decimal import Decimal as D
from pathlib import Path
import sys
import unittest

sys.path.insert(0,str(Path(__file__).resolve().parent))
from cash import allocation, execution
from minute_audit import trend


class Morning(unittest.TestCase):
    def test_cutoff(self):
        start=datetime.fromisoformat('2026-05-14T10:00:00+03:00')
        def key(minutes):
            return (start+timedelta(minutes=minutes)).isoformat()
        earlier={key(i):(0,0,0,100,5) for i in range(-95,0,5)}
        earlier[key(-601)]=(0,0,0,1,1)
        earlier[key(-1)]=(0,0,0,999,0)
        earlier[key(2)]=(0,0,0,101,7)
        earlier[key(5)]=(0,0,0,1,1)
        self.assertEqual(trend(earlier,start+timedelta(minutes=4)),'insufficient')
        self.assertEqual(trend(dict(reversed(earlier.items())),start+timedelta(minutes=5)),'above')
        earlier[key(4)]=(0,0,0,100,1)
        self.assertEqual(trend(earlier,start+timedelta(minutes=9)),'not_above')
        earlier.pop(key(-95))
        self.assertEqual(trend(earlier,start+timedelta(minutes=5)),'insufficient')

    def test_trade(self):
        buy=dict(Entry=True,Shares=10,CandleOpen=100,Price='100.1',Tick=.05,MinuteVolume=213,
                 Lot=10,EntryOrder={'Shares':'20'},CommissionRub='.5005')
        sale=dict(buy,Entry=False,Price='99.9',CommissionRub='.4995')
        a,b=execution(buy,1),execution(sale,1)
        self.assertEqual(a['gross']+b['gross'],0)
        self.assertEqual(sum(a[k]+b[k] for k in ('spread','slip','fees','rounding')),3)
        for wrong in (dict(buy,MinuteVolume=199),dict(buy,CommissionRub='0'),
                      dict(buy,Price='100.05'),dict(buy,MinuteVolume=400)):
            with self.assertRaises((AssertionError,ValueError,RuntimeError)):
                execution(wrong,1)

    def test_pairing(self):
        a=dict(period='early',delay='2',cost='base',ticker='T',strategy='1',opened='d',
               unit='10',shares=3,net=D(1),closed='t',mark=D(0))
        b=dict(a,shares=4,net=D(2))
        diff=allocation([a],[b])
        self.assertEqual(diff['size'],D('.5'))
        self.assertEqual(diff['sale'],D('.5'))
        diff=allocation([a],[dict(b,opened='f')])
        self.assertEqual((diff['same'],diff['removed'],diff['added'],diff['total']),(0,-1,2,1))


if __name__=='__main__':
    unittest.main()
