"""Focused regression checks for cash, repeated entries, calendar and research gates."""
import unittest
from decimal import Decimal as D
if __package__:
    from .entry_scope import cash_replay, preselect, distribution
    from .entry_guards import protected_entry
else:
    from entry_scope import cash_replay, preselect, distribution
    from entry_guards import protected_entry

def fill(m, buy, n, price):
    return dict(minute=m, confirmedMinute=m+1, buy=buy, shares=n, price=price)

def score(net, entries, closed, left):
    return dict(state='OPEN_POSITION' if left else 'COMPLETE', entries=entries,
                closed=closed, residualShares=left, netRub=net)

class Cash(unittest.TestCase):
    def setUp(self):
        self.policy=dict(SessionFrom=600, SessionUntil=1120, EntryFrom=615, EntryUntil=860, MaxEntries=2,
                         OrderRub=50000, CommissionBP=5)
        self.orders=[fill(616,True,5,100),fill(646,False,2,110),fill(647,False,3,105),
                     fill(861,True,1,120),fill(900,False,1,115)]
    def replay(self,orders,net='29.365',stress=False):
        return cash_replay(['2026-12-15'],[score(net,2,2,0)],[orders],self.policy,stress)
    def test_partial_rebuy(self):
        # 535 + 115 received, 500 + 120 paid. Total commission 0.635.
        s=self.replay(self.orders)
        self.assertEqual((s['closed'],s['wins'],s['sales'],s['additional'],s['open']),(2,1,3,1,0))
        self.assertEqual((s['realized'],s['fees'],s['paid']),(D('29.365'),D('.635'),620))
    def test_stress(self):
        orders=[dict(x,minute=x['minute']+1,confirmedMinute=x['minute']+2)for x in self.orders]
        self.assertEqual(self.replay(orders,'28.730',True)['fees'],D('1.270'))
    def test_open_and_carry(self):
        days=['2026-12-15','2026-12-16']
        partial=score('19.79',1,0,3)
        s=cash_replay(days[:1],[partial],[self.orders[:2]],self.policy,False)
        self.assertEqual((s['partial'],s['realized'],s['open'],s['paid']),(D('19.79'),0,3,0))
        s=cash_replay(days,[partial,score('14.6925',0,1,0)],[self.orders[:2],[self.orders[2]]],self.policy,False)
        self.assertEqual((s['overnight'],s['wins'],s['realized']),(1,1,D('34.4825')))
    def test_split_after_partial_sale(self):
        days=['2026-04-16','2026-04-17']
        orders=[self.orders[:2],[fill(616,False,30,10.5)]]
        scores=[score('19.79',1,0,3),score('14.6925',0,1,0)]
        s=cash_replay(days,scores,orders,self.policy,False,splits={days[1]:10})
        self.assertEqual((s['closed'],s['paid'],s['realized']),(1,500,D('34.4825')))
        for splits in ({},{days[1]:0},{days[1]:2},{'2026-04-15':10}):
            with self.assertRaises(ValueError):cash_replay(days,scores,orders,self.policy,False,splits=splits)
    def test_input_contract(self):
        for i,edit in [(0,dict(minute=615,confirmedMinute=616)),(3,dict(minute=862,confirmedMinute=863)),
                (0,dict(shares=True)),(0,dict(price='NaN')),(0,dict(price=0)),(0,dict(price=-10)),
                (1,dict(shares=6)),(2,dict(buy=True)),(2,dict(confirmedMinute=100)),
                (0,dict(short=True)),(0,dict(price=20000)),(0,dict(buy=1)),(4,dict(minute=1120,confirmedMinute=1121))]:
            with self.subTest(edit=edit),self.assertRaises(ValueError):
                v=self.orders.copy();v[i]={**v[i],**edit};self.replay(v)
    def test_missing_fee_and_double_count(self):
        for net in ('30','28.73','29.364999'):
            with self.subTest(net=net),self.assertRaises(ValueError):self.replay(self.orders,net)
    def test_policy(self):
        for change in [dict(MaxEntries=1),dict(allowShort=True),dict(AllowShort=True,allowShort=False),
                       dict(EntryUntil=1120),dict(CommissionBP=0),dict(restingEntry={'windowMinutes':2})]:
            with self.subTest(policy=change),self.assertRaises(ValueError):
                self.policy.update(change);self.replay(self.orders)
            self.setUp()
    def test_calendar(self):
        for dates in [['2026-12-15']*2,['2026-13-01'],['2026-12-16','2026-12-15'],[]]:
            with self.subTest(days=dates), self.assertRaises(ValueError):
                cash_replay(dates,[score('0',0,0,0)]*len(dates),[None]*len(dates),self.policy,False)

class Selection(unittest.TestCase):
    def test_no_future(self):
        rows=[dict(mode='reference',cost=c,number=12,ticker='A',mid='2026-09-01',first=1,firstClosed=10)
              for c in ('base','double-cost-delay')]
        self.assertTrue(preselect(rows));rows[1]['second']=-10000
        self.assertTrue(preselect(rows));rows[0]['firstClosed']=9
        self.assertFalse(preselect(rows));rows[1]['ticker']='B'
        with self.assertRaises(ValueError):preselect(rows)
        with self.assertRaises(ValueError):preselect([rows[0]]*2)
    def test_unknown_parent(self):
        for number in (0,135,2052):
            with self.assertRaises(ValueError):protected_entry(number,'bars.close>0')
    def test_do_not_count_zero(self):
        self.assertEqual(distribution(map(D,['-1','0','1'])),dict(count=3,positive=1,negative=1,median=0))

if __name__=='__main__':unittest.main()
