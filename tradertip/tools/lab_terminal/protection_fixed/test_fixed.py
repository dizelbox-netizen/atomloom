"""Boundaries for hypothetical orders, calendar changes and frozen observations."""
from decimal import Decimal as D
from pathlib import Path
from tempfile import TemporaryDirectory
import gzip,json,runpy,unittest

HERE=Path(__file__).resolve().parent
a=runpy.run_path(str(HERE/'analyze.py'))
cash=runpy.run_path(str(HERE/'cash.py'))
T=a['ts']('2026-11-03T10:15:00+03:00')
DOC=a['v']['DOC']


class TestExecution(unittest.TestCase):
    def setUp(self):
        self.due=T+180
        self.limit=D('99.9')
        self.tick=D('.1')
        self.order=dict(At=T,Due=self.due,Resolved=self.due,Limit='99.9',State='filled',
                        Price='99.9',Volume=40,Net='-0.3999')
        self.pos=dict(Price='100',Shares=2,Native=[],Weak=dict(Signals=[T],Attempts=[self.order]))
        self.limits={T:(self.limit,self.tick)}

    def verify(self,price=100,volume=40):
        def opening(at):
            self.assertEqual(at,self.due-60)
            return (price,0,0,0,volume)
        return a['execution'](self.pos,'Weak',self.limits,1,2,opening)

    def test_minimum_price_and_volume(self):
        self.assertEqual(len(self.verify()),1)
        with self.assertRaises(ValueError):
            self.verify(100,39)

    def test_volume_and_price_outcomes(self):
        for volume,price,state in [(39,100,'volume'),(40,99,'price'),(39,99,'both'),(0,100,'no_print')]:
            self.order.update(State=state,Volume=volume,Net='0',Price=('99.9' if price==100 else '98.9') if volume else '0')
            self.verify(price,volume)

    def test_priority_before_confirmation(self):
        self.pos['Native']=[self.due-60]
        with self.assertRaises(ValueError):
            self.verify()
        self.order.update(State='conflict',Resolved=self.due-60,Volume=0,Price='0',Net='0')
        a['execution'](self.pos,'Weak',self.limits,1,2,lambda t:self.fail('future price used'))

    def test_same_minute_fill_precedes_decision(self):
        self.pos['Native']=[self.due]
        self.verify()
        self.pos['Native']=[T]
        with self.assertRaises(ValueError):
            self.verify()

    def test_no_duplicate_or_late_order(self):
        self.pos['Weak']['Signals']+=[T+60,self.due]
        self.verify()
        self.pos['Weak']['Attempts'].append(self.order)
        with self.assertRaises(ValueError):
            self.verify()

    def test_changed_request_or_execution(self):
        for field,replacement in [('Limit','99.8'),('Net','-0.39'),('Due',self.due-60),('Resolved',self.due+60)]:
            saved=self.order[field]
            self.order[field]=replacement
            with self.assertRaises(ValueError):
                self.verify()
            self.order[field]=saved


class TestData(unittest.TestCase):
    def test_changed_tick_between_days(self):
        terms=json.loads(gzip.decompress((DOC/'terms.json.gz').read_bytes()))
        pos=dict(Ticker='SMLT',Opened=a['ts']('2026-11-02T15:03:00+03:00'),Shares=87,Tick=.2,
                 Samples=[dict(At=T,Count=3,Tick=.1)])
        self.assertEqual(a['check_dates'](terms,pos),1)
        self.assertEqual(a['quote'](254.1,D('.1'),1),D('253.9'))
        self.assertEqual(a['quote'](254.1,D('.2'),1),D('253.8'))
        pos['Samples'][0]['Tick']=.2
        with self.assertRaises(ValueError):
            a['check_dates'](terms,pos)

    def test_decision_sequence_resets_after_gap(self):
        pos=dict(Opened=T-600,Price='100',End=1120,Ticker='TEST',Native=[],Spread=.0004,
                 Samples=[dict(At=T,Tick=.1,Count=2),dict(At=T+180,Tick=.1,Count=1)],
                 Weak=dict(Signals=[]),Persistent=dict(Signals=[]))
        prices=lambda t:(0,0,0,99-(t-(T-60))/300,1000)
        self.assertEqual(a['candidates'](pos,1,2,prices),(3,{}))
        pos['Samples']=[dict(At=T,Tick=.1,Count=3)]
        with self.assertRaises(ValueError):
            a['candidates'](pos,1,2,prices)
        pos['Weak']['Signals']=[T+120]
        self.assertIn(T+120,a['candidates'](pos,1,2,prices)[1])

    def test_truncated_or_forged_data(self):
        with TemporaryDirectory() as tmp:
            p=Path(tmp)/'observations.json.gz'
            p.write_bytes(gzip.compress(b'{}'))
            with self.assertRaisesRegex(ValueError,'changed data'):
                cash['verify'](p.parent)
            data=json.loads(gzip.decompress((DOC/p.name).read_bytes()))
            data['installed']=True
            p.write_bytes(gzip.compress(json.dumps(data).encode()))
            with self.assertRaisesRegex(ValueError,'scope'):
                a['inputs'](p)

    def test_no_december_prices(self):
        with self.assertRaisesRegex(ValueError,'research dates'):
            a['tape']({},'SMLT',a['ts']('2026-12-01T10:01:00+03:00'))


if __name__=='__main__':
    unittest.main()
