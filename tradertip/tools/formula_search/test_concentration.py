import unittest
from copy import deepcopy

from concentration import TAGS, group, normalized, summary
from search import pack, sha


class ResultsTest(unittest.TestCase):
    def setUp(self):
        base = dict(executionAuthorized=False, validatedOOS=False)
        self.scope = sha(pack(base))
        m = dict(Closed=10, Entries=11, ClosedNetRub='1', NetRub='2', WithoutBestFiveRub='-5',
                 MaxDrawdownPct='0.001', controlNetRub='6', ClosedExecutionCostRub='40',
                 From='2026-01-03', Through='2026-03-04', Warmup=30, Sessions=45)
        row = dict(ticker='X', kind='lab', candidate=False, profitable=True, key='a',
                   metrics={tag: dict(m) for tag in TAGS})
        self.rows = [row, dict(deepcopy(row), key='b', kind='variant')]
        self.report = dict(base, dataKind='PREVIOUSLY_VIEWED_HISTORY', scope=base, ranking=self.rows,
                           sourcePlan='p', review=dict(base, state='complete', pending=0, errors=0, sourcePlan='p',
                                                       positive=2, done=3, total=3, candidates=0))

    def test_distinct_dates_fees_controls_and_tickers(self):
        def value():
            return summary(self.report, self.scope, True)
        self.assertEqual(value()['laboratory']['pairs'], 1)
        self.assertEqual(value()['all']['distinctSummaries'], 1)
        m = self.rows[1]['metrics']['late5']
        m.update(NetRub='2.000', controlNetRub='7')
        self.assertEqual(value()['all']['distinctSummaries'], 1)
        self.assertEqual(value()['all']['distinctIncludingControl'], 2)
        for name, other in [('ClosedExecutionCostRub', '41'), ('From', '2026-01-04'), ('Entries', 10)]:
            old, m[name] = m[name], other
            self.assertEqual(value()['all']['distinctSummaries'], 2)
            m[name] = old
        self.rows[1]['ticker']='Y'
        self.assertEqual(value()['all']['distinctSummaries'], 2)

    def test_hide_stale_partial_invalid_and_missing_scenarios(self):
        for key, val in [('dataKind','OTHER'), ('executionAuthorized',True), ('sourcePlan','new')]:
            self.assertEqual(summary(dict(self.report, **{key: val}), self.scope, True), {'state':'unverified'})
        self.assertEqual(summary(self.report, 'old', True), {'state':'unverified'})
        self.assertEqual(summary(self.report, self.scope, False), {'state':'snapshot_changed'})
        self.report['review']['pending']=1
        self.assertEqual(summary(self.report, self.scope, True), {'state':'incomplete'})
        self.report['review']['pending']=0
        self.rows[0]['metrics']['early2']['NetRub']='NaN'
        self.assertEqual(summary(self.report, self.scope, True), {'state':'unverified'})
        self.rows[0]['metrics'].pop('early2')
        self.assertEqual(summary(self.report, self.scope, True), {'state':'unverified'})

    def test_same_buy_does_not_imply_same_sales(self):
        slots = {k:dict(entries=[('ABC','10:02')], sessions=['a','b'], fills='h') for k in TAGS}
        a = dict(number=123, ticker='ABC',scenarios=slots)
        b = dict(deepcopy(a), number=456)
        self.assertEqual(group([a,b])[0]['signatures'],1)
        b['scenarios']['late5']['fills']='changed'
        report, hits=group([a,b])
        self.assertEqual(report['signatures'],2)
        self.assertEqual(len(hits),4)
        self.assertEqual(report['events']['late5']['repeated'],1)
        with self.assertRaises(ValueError):
            group([a,a])
        with self.assertRaises(ValueError):
            group([dict(a,ticker='B')])
        del b['scenarios']['late5']
        with self.assertRaises(ValueError):
            group([a,b])

    def test_moscow_minutes(self):
        f=dict(SourceMinute='2026-08-28T07:07:00+00:00', Buy=True, Entry=True,
               Price='4.50', CommissionRub='0.05', Ticker='ABC', Shares=1)
        self.assertEqual(normalized(f)[1],'2026-08-28T10:07:00+03:00')
        for time in ('2026-08-28T07:07:00','2026-08-28T07:07:01+00:00'):
            with self.assertRaises(ValueError):
                normalized(dict(f,SourceMinute=time))
