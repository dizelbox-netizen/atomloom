from copy import deepcopy
from decimal import Decimal as D
from unittest import TestCase
from day_consistency import number,day_summary,evaluate,flat_trades,bridge

STRESS='double-cost-delay'

def receipt(profit=(1,2,3,4,5,6),closed=20,last=None,control=0):
    days=[]
    for i,amount in enumerate(profit):
        r=dict(state='COMPLETE',closed=closed if not i else 0,residualShares=0,netRub=str(amount))
        if i==0 or i==len(profit)-1 and last is not None:
            r.update(state='OPEN_POSITION',residualShares=1,markedNetRub=str(100 if i==0 else last))
        fixed=dict(state='COMPLETE',closed=1 if not i else 0,residualShares=0,netRub=str(control if not i else 0))
        arms=dict(formula=r,unconditional=fixed)
        days.append(dict(day='2026-11-%02d'%(i+1),scenarios={'base':arms,STRESS:deepcopy(arms)}))
    count=1+(last is not None)
    summary=dict(completeSessions=len(days)-count,markedSessions=count,closed=closed,observedNetRub=str(sum(profit)))
    if last is not None:summary['withMarksNetRub']=str(sum(profit)+last)
    totals=dict(formula=summary,unconditional=dict(completeSessions=len(days),closed=1,observedNetRub=str(control)))
    return dict(days=days,totals={'base':totals,STRESS:deepcopy(totals)},executionAuthorized=False,validatedOOS=False)


def fill(i,opening,n,price,fee,net):
    return dict(SourceMinute=f'2026-11-05T10:{i:02d}:00+03:00',Ticker='VKCO',Entry=opening,
                Buy=opening,Shares=n,Price=str(price),CommissionRub=str(fee),RealizedNetRub=str(net))


class TestConsistency(TestCase):
    def test_exact(self):
        for v in (True,None,0.25,'-inf','NaN','xx'):
            with self.assertRaises(ValueError):number(v)

    def test_only_final_mark(self):
        stats=evaluate(receipt(last=2),'0.01')['normal']
        self.assertEqual([stats[k] for k in ('realized','net','withoutBest','withoutFive','afterLoss')],[21,23,15,1,1])
        self.assertEqual(stats['bestDay'],'2026-11-06')
        self.assertEqual(evaluate(receipt(),'5')['stress']['net'],21)

    def test_selection_requires_two_costs_and_control(self):
        self.assertTrue(evaluate(receipt(),'0.1')['selected'])
        self.assertFalse(evaluate(receipt(closed=19),'2')['selected'])
        self.assertFalse(evaluate(receipt(control=21),'1')['selected'])
        self.assertFalse(evaluate(receipt(),'0')['selected'])
        r=receipt()
        r['days'][0]['scenarios'][STRESS]['unconditional']['netRub']='25'
        r['totals'][STRESS]['unconditional']['observedNetRub']='25'
        self.assertFalse(evaluate(r,'1')['selected'])

    def test_open_gain_never_qualifies_and_loss_counts(self):
        self.assertFalse(evaluate(receipt(last=-1),'1')['selected'])
        self.assertFalse(evaluate(receipt((1,2,3,4,5),last=50),'1')['selected'])
        r=evaluate(receipt((-5,-4)),'1')['normal']
        self.assertEqual((r['best'],r['bestDay'],r['withoutFive']),(0,None,-9))
        self.assertEqual(evaluate(receipt((2,2)),'1')['normal']['bestDay'],'2026-11-01')

    def test_incomplete_or_inconsistent(self):
        for k,v in [('closed',19),('closed',True),('markedSessions',2),('completeSessions',4),
                    ('observedNetRub','22'),('withMarksNetRub','25')]:
            r=receipt()
            r['totals'][STRESS]['formula'][k]=v
            with self.assertRaises(ValueError):evaluate(r,'1')
        for k,v in [('state','UNKNOWN_BALANCE'),('state','MISSING_DATA'),('pausedMark',True),
                    ('residualShares',0),('markedNetRub','NaN'),('netRub',None),('closed',False)]:
            r=receipt()
            r['days'][0]['scenarios']['base']['formula'][k]=v
            with self.assertRaises(ValueError):evaluate(r,'1')

    def test_duplicates_and_empty(self):
        for changes in (dict(days=[]),dict(executionAuthorized=True),dict(validatedOOS=True)):
            with self.assertRaises(ValueError):evaluate({**receipt(),**changes},'1')
        for day in ('2026-11-01','2026-10-31','2026-02-30'):
            r=receipt()
            r['days'][1]['day']=day
            with self.assertRaises(ValueError):evaluate(r,'1')

    def setUp(self):
        self.fills=[fill(1,True,3,100,'.3',0),fill(2,False,1,101,'.101','.799'),
                    fill(3,False,2,102,'.204','3.596')]

    def test_partial_and_open(self):
        done,active=flat_trades(self.fills[:2])
        self.assertEqual((len(done),active['sold']),(0,1))
        done,active=flat_trades(self.fills)
        self.assertIsNone(active)
        self.assertEqual(next(iter(done.values()))['net'],D('4.395'))

    def test_malformed_fills(self):
        for k,v in [('Entry',1),('Buy',1),('CommissionRub','.31'),('Ticker','MAGN'),('Shares',0),
                    ('Price','0'),('SourceMinute','2026-11-05T10:02:00'),('SourceMinute',self.fills[0]['SourceMinute']),
                    ('SourceMinute','2026-11-05T10:02:30+03:00'),('RealizedNetRub','1')]:
            rows=deepcopy(self.fills)
            rows[1][k]=v
            with self.assertRaises(ValueError):flat_trades(rows)
        for rows in [self.fills[1:],self.fills+[self.fills[0]],self.fills[:1]+[fill(2,True,1,100,0,0)]]:
            with self.assertRaises(ValueError):flat_trades(rows)

    def test_bridge_conserves_money(self):
        def account(fills,other):
            closed,held=flat_trades(fills)
            return dict(closed=closed,other=D(other),net=sum(x['net']for x in closed.values())+D(other))
        a=account(self.fills,'0')
        b=account([fill(1,True,1,100,'.1',0),fill(3,False,1,102,'.102','1.798')],'1.01')
        result,rows=bridge(a,b)
        self.assertEqual(result['sizeEffect'],D('-2.93'))
        self.assertEqual(result['exitEffect'],D('.333'))
        self.assertEqual(result['delta'],D('-1.587'))
        self.assertEqual(bridge(a,account([],'0'))[0]['removedEffect'],-a['net'])
        with self.assertRaises(ValueError):bridge(a,{**b,'net':0})
        next(iter(b['closed'].values()))['fee']=D('0.11')
        with self.assertRaises(ValueError):bridge(a,b)
