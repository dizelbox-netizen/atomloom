import unittest
from copy import deepcopy
from decimal import Decimal as D

from interval_ledger import audit


class IntervalLedgerTest(unittest.TestCase):
    days=['2026-10-01','2026-10-02']

    def setUp(self):
        def row(index,chosen,cash,balance,score,fills):
            return dict(Slots=1,Slot=0,Minutes=5,Day=self.days[index],Scenario='base',
                        Chosen=chosen,Cash=str(cash),Limit='6250' if chosen else '0',
                        Balance=str(balance),Score=score,Fills=fills)

        def fill(index,m,buy,n):
            t=self.days[index]+'T10:'
            minute=lambda k:t+str(k).zfill(2)+':00+03:00'
            px=D('100.1' if buy else '99.9')
            return dict(Buy=buy,Entry=buy,Arm='formula',Scenario='base',Ticker='S',
                        EligibleAt=minute(6),SourceMinute=minute(m),KnownAt=minute(m+1),
                        Tick=.1,Lot=2,MinuteVolume=400,Shares=n,DataSHA256='pin',
                        Price=str(px),CommissionRub=str(px*n*D('.0005')),CandleOpen=100,
                        RealizedNetRub=str(0 if buy else D('-.30')*n))

        self.rows=[row(0,'S','997996.999',1000000,
                    dict(entries=1,closed=0,netRub='0',state='OPEN_POSITION',residualShares=20,
                         residualTicker='S',markedNetRub='-6'),
                    [fill(0,6,True,10),fill(0,8,True,10)]),
                   row(1,'',999994,999994,
                    dict(entries=0,closed=1,netRub='-6',state='COMPLETE',residualShares=0),
                    [fill(1,6,False,6),fill(1,7,False,14)])]

    def run_check(self):
        return audit(self.rows,self.days,0,lambda *_:(D(100),400),order_limit=50000)

    def test_four_fills_one_trade(self):
        result=self.run_check()
        self.assertEqual((result['entries'],result['closed'],result['fills'],result['net']),(1,1,4,-6))
        self.assertEqual(result['trades'][0]['sales'],2)

    def test_reject_early_budget_and_bad_clock(self):
        first=self.rows[0]['Fills'][0]
        first.update(Shares=14,CommissionRub='.7007')
        with self.assertRaisesRegex(ValueError,'premature'):self.run_check()
        first.update(Shares=10,CommissionRub='.5005')
        self.rows[0]['Fills'][1].update(SourceMinute='2026-10-01T10:11:00+03:00',KnownAt='2026-10-01T10:12:00+03:00')
        with self.assertRaisesRegex(ValueError,'outside buy'):self.run_check()

    def test_reject_overlapping_partitions(self):
        single=self.rows
        self.rows=[]
        for r in single:
            for i in [0,1]:
                clone=deepcopy(r)
                clone.update(Slots=2,Slot=i,Cash=str(D(r['Cash'])-500000),Balance=str(D(r['Balance'])-500000))
                self.rows.append(clone)
        with self.assertRaisesRegex(ValueError,'already reserved'):self.run_check()

    def test_reject_unbacked_prices_fees_cash_volume_and_marks(self):
        saved=deepcopy(self.rows)
        for field,value in [('Price','100'),('CommissionRub','0'),('MinuteVolume',220),('CandleOpen',101),
                            ('Lot',3),('Shares',28),('EligibleAt','2026-10-01T10:07:00+03:00')]:
            self.rows=deepcopy(saved)
            self.rows[0]['Fills'][0][field]=value
            with self.subTest(field=field), self.assertRaises(ValueError):self.run_check()
        self.rows=deepcopy(saved)
        self.rows[0]['Cash']='998000'
        with self.assertRaisesRegex(ValueError,'cash transfer'):self.run_check()
        self.rows=saved
        self.rows[0]['Score'].pop('markedNetRub')
        with self.assertRaisesRegex(ValueError,'unmarked'):self.run_check()

    def test_exit_after_morning_buy_requires_explicit_model(self):
        r=self.rows[0]
        for j,trade in enumerate(deepcopy(self.rows[1]['Fills'])):
            trade.update(SourceMinute=f'2026-10-01T10:{15+j}:00+03:00',EligibleAt='2026-10-01T10:15:00+03:00',
                         KnownAt=f'2026-10-01T10:{16+j}:00+03:00')
            r['Fills'].append(trade)
        r.update(Cash='999994',Balance='999994',Score=dict(entries=1,closed=1,state='COMPLETE',netRub='-6',residualShares=0))
        def validate(on):
            return audit([r],self.days[:1],0,lambda *_:(D(100),400),order_limit=50000,intraday_exits=on)
        self.assertEqual(validate(True)['net'],-6)
        with self.assertRaisesRegex(ValueError,'unmatched'):validate(False)

    def test_only_confirmed_predecision_exit_releases_cash(self):
        r=self.rows[1]
        r.update(Chosen='T',Limit='6250')
        def validate():
            return audit(self.rows,self.days,0,lambda *_:(D(100),400),order_limit=50000,intraday_exits=True)
        with self.assertRaisesRegex(ValueError,'unconfirmed turnover'):validate()
        for j,f in enumerate(r['Fills']):
            f.update(SourceMinute=f'2026-10-02T10:0{3+j}:00+03:00',KnownAt=f'2026-10-02T10:0{4+j}:00+03:00',
                     EligibleAt='2026-10-02T10:03:00+03:00')
        self.assertEqual(validate()['net'],-6)
        r.update(Chosen='S')
        with self.assertRaisesRegex(ValueError,'already reserved'):validate()
