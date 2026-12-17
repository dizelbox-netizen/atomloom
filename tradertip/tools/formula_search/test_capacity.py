import unittest
from copy import deepcopy
from capacity import reconcile,compare_omission


class SingleSlot(unittest.TestCase):
    def setUp(self):
        self.policy = dict(CommissionBP=5,VolumeShare=.05)
        self.days = []
        for i,(gain,qty,div) in enumerate([('0',10,'0'),('8.596',6,'1'),('5.397',0,'0')],1):
            row=dict(state='OPEN_POSITION' if qty else 'COMPLETE',residualShares=qty,entries=int(i==1),
                     closed=int(i==3),netRub=gain,dividendNetRub=div)
            if qty:
                row.update(residualTicker='A',markedNetRub='3')
            self.days.append(dict(day=f'2026-11-0{i}',scenarios={'base':dict(formula=row)}))
        self.totals=dict(closed=1,observedNetRub='13.993',withMarksNetRub='13.993')
        self.fills=[]
        for i,(qty,px,fee,gain) in enumerate([(10,100,'.5','0'),(4,102,'.204','7.596'),(6,101,'.303','5.397')],1):
            prefix=f'2026-11-0{i}T10:'
            self.fills.append(dict(Arm='formula',Scenario='base',Entry=i==1,Buy=i==1,Shares=qty,Lot=2,
                Ticker='A',Price=str(px),CommissionRub=fee,RealizedNetRub=gain,MinuteVolume=200,
                SourceMinute=prefix+'06:00+03:00',KnownAt=prefix+'07:00+03:00',EligibleAt=prefix+'06:00+03:00'))

    def replay(self):
        return reconcile(self.days,self.totals,self.fills,'base',self.policy)

    def test_accounting_and_partial_exit(self):
        r=self.replay()
        self.assertEqual((r['closed'],r['trades'][0]['sales'],r['closedRub'],r['netRub']),(1,2,'12.993','13.993'))
        self.assertEqual(r['history'][1]['netRub'],'11.596')
        self.days.pop()
        self.fills.pop()
        self.totals=dict(closed=0,observedNetRub='8.596',withMarksNetRub='11.596')
        r=self.replay()
        self.assertEqual((r['remaining'],r['closed'],r['held']['netRub']),(6,0,'7.596'))

    def test_reject_ambiguous_or_impossible_fills(self):
        for k,v in [('Ticker','X'),('Arm','control'),('CommissionRub','0'),('Lot',3),('MinuteVolume',20),
                    ('EligibleAt','2026-11-02T10:08:00+03:00'),('KnownAt','2026-11-02T10:07:00'),
                    ('RealizedNetRub','8.596')]:
            previous=self.fills[1][k]
            self.fills[1][k]=v
            with self.assertRaises(ValueError):
                self.replay()
            self.fills[1][k]=previous
        self.days[1]['scenarios']['base']['formula'].pop('markedNetRub')
        with self.assertRaises(ValueError):
            self.replay()

    def test_omission_rejects_earlier_changes(self):
        a=self.replay()
        b=deepcopy(a)
        with self.assertRaises(ValueError):
            compare_omission(a,b,0)
        b['trades'][0].update(ticker='X',entry='2026-11-02')
        self.assertEqual(compare_omission(a,b,0)['added'],[('2026-11-02','X')])
        b['trades'][0]['entry']='2026-10-30'
        with self.assertRaises(ValueError):
            compare_omission(a,b,0)
