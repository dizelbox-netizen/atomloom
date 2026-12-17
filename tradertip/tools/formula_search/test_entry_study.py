"""Regression tests for decision-time evidence, cost independence and trade arithmetic."""
from copy import deepcopy
from decimal import Decimal as D
import unittest

from entry_report import closing_costs, trade_statistics
from entry_selection import COSTS, classify, early_screen
from entry_study import accepts, orders, verify
from stability import ledger
from test_stability import example


def vote():
    return dict(At='2026-01-01T11:58:00+03:00',Number=42,Ticker='SBER',EligibleTickers=1,
                Votes=dict(FirstInterval=5,Best=1,BestCount=1,Count=2,SeveralIntervals=True),
                Context=dict(HourReady=True,RangeBP=96,Turnover5=5000000,
                             RangeOK=True,VolumeOK=True,TrendOK=True))


def observation():
    run=example()
    run.update(Delay=2, EntryBudgetCounts={})
    for kind in COSTS:
        study=dict(Orders=[vote()],Candidates=1,Rejected=0)
        run['EntryBudgetCounts'][kind]=dict(formula=dict(Study=study,Attempts=1))
    return run


class DecisionStudyTest(unittest.TestCase):
    def test_exact_thresholds_and_distinct_intervals(self):
        o=vote()
        for gate in ('', 'trend', 'range', 'frames', 'joint'):
            self.assertTrue(accepts(gate,o))
        o['Votes']['SeveralIntervals']=False
        self.assertTrue(accepts('trend',o))
        self.assertFalse(accepts('frames',o))
        self.assertFalse(accepts('joint',o))
        o['Context'].update(RangeBP=95.999,RangeOK=False)
        self.assertFalse(accepts('range',o))
        o['Context'].update(Turnover5=4999999,VolumeOK=False)
        self.assertFalse(accepts('trend',o))

    def test_missing_hour_and_invalid_observations(self):
        o=vote()
        o['Context'].update(HourReady=False,RangeOK=False,RangeBP=0,VolumeOK=False,TrendOK=False,Turnover5=0)
        self.assertTrue(accepts('frames',o))
        self.assertFalse(accepts('joint',o))
        for group,patch in [('Votes',dict(BestCount=3)),('Votes',dict(Best=float('nan'))),
                            ('Votes',dict(Count=1)),('Context',dict(RangeBP=96)),
                            ('Context',dict(Turnover5=5000000)),('Context',dict(TrendOK=True))]:
            case=deepcopy(o)
            case[group].update(patch)
            with self.assertRaises(ValueError):
                accepts('',case)
        with self.assertRaises(ValueError):
            accepts('unexpected',o)

    def test_fills_match_eligible_time_once(self):
        allowed={(42,'SBER')}
        self.assertEqual(orders(observation(),'joint',allowed),[vote()])
        for patch in (dict(EligibleAt='2026-01-01T12:01:00+03:00'),dict(Ticker='LKOH'),dict(strategyID='44')):
            r=observation()
            r['Fills'][0].update(patch)
            with self.assertRaises(ValueError):
                orders(r,'joint',allowed)
        r=observation()
        r['Fills'].append(r['Fills'][0])
        with self.assertRaises(ValueError):
            orders(r,'joint',allowed)

    def test_rejections_and_unfilled_attempts(self):
        r=observation()
        c=r['EntryBudgetCounts'][COSTS[1]]['formula']
        c['Study']['Orders'].append(dict(vote(),At='2026-01-01T12:15:00+03:00'))
        c['Attempts']=c['Study']['Candidates']=2
        self.assertEqual(len(orders(r,'',{(42,'SBER')})),1)
        c['Study']['Rejected']=1
        with self.assertRaises(ValueError):
            orders(r,'range',{(42,'SBER')})

    def test_gate_control_and_coverage_cannot_be_substituted(self):
        selection=dict(strategies=[],studyGate='frames')
        v=dict(Policy={},Runs=[dict(ReplayBudget={'StudyGate':'trend'},BaseControl={},Sessions=4)])
        with self.assertRaisesRegex(ValueError,'decision rule'):
            verify(v,selection,'early',v)
        with self.assertRaisesRegex(ValueError,'normal-cost control'):
            verify(v,selection,'early',v,reference_run=dict(Runs=[dict(BaseControl={'NetRub':1})]))
        with self.assertRaisesRegex(ValueError,'study mode'):
            verify(v,selection,'early',dict(v,Policy={'MaxEntries':1}))
        v['Runs'][0].update(ReplayBudget=dict(StudyGate='frames'),BaseFormula=dict(Covered=3,Checks={}))
        with self.assertRaisesRegex(ValueError,'coverage'):
            verify(v,selection,'early',v)

    def test_classification_needs_all_four_early_results(self):
        rows=[dict(delay=d,cost=c,closed=10,net='-0.01') for d in (2,5) for c in COSTS]
        pairs={(42,'SBER'):rows,(43,'LKOH'):[dict(r,net='0.01',closed=1) for r in rows]}
        self.assertEqual(classify(pairs)['losses'],[(42,'SBER')])
        self.assertEqual(classify(pairs)['profits'],[(43,'LKOH')])
        for patch in (dict(closed=9),dict(net='0'),dict(net='0.01')):
            self.assertFalse(classify({(1,'A'):[dict(rows[0],**patch),*rows[1:]]})['losses'])
        pairs[(43,'LKOH')][0]['closed']=0
        self.assertFalse(classify(pairs)['profits'])
        for malformed in (rows[:3],rows[::-1],rows+rows):
            with self.assertRaises(ValueError):
                classify({(1,'A'):malformed})
        with self.assertRaises(ValueError):
            early_screen({},dict(Runs=[dict(Period='late',Delay=d) for d in (2,5)]))

    def test_separate_costs_and_partial_closings(self):
        r=example()
        for f,px in zip(r['Fills'],('9.9','11.1','12.6')):
            f.update(Scenario='base',CandleOpen=px)
        self.assertEqual(ledger(r,{(42,'SBER')},scenario='base')['closedRub'],'5.1')
        self.assertEqual(closing_costs(r['Fills']),[(D('1.5'),D('12'))])
        self.assertEqual(closing_costs(r['Fills'][:-1]),[])
        r['Fills'][-1]['Scenario']=COSTS[1]
        with self.assertRaises(ValueError):
            ledger(r,{(42,'SBER')},scenario='base')
        with self.assertRaises(ValueError):
            closing_costs(r['Fills'][1:])

    def test_expectancy_and_streaks(self):
        m=trade_statistics([-2,-1,0,-1,9])
        self.assertEqual((m['meanNet'],m['meanWin'],m['winRate'],m['losingStreak'],m['profitFactor']),
                         (1,9,20,2,2.25))
        self.assertIsNone(trade_statistics([])['winRate'])
        self.assertIsNone(trade_statistics([1,2])['profitFactor'])
        self.assertEqual(trade_statistics([-3,-4])['profitFactor'],0)
        with self.assertRaises(ValueError):
            trade_statistics(['NaN'])
