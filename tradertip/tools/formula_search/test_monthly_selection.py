import copy
import unittest
from datetime import date
from decimal import Decimal
from fractions import Fraction

from monthly_selection import local_day, score, winners, schedule, apply_schedule


JUNE = date(2026, 6, 1)


def trade(net='1', debit='100', stamp='2026-05-31T20:59:00+00:00'):
    return dict(entered='2026-01-01T10:00:00+03:00', closed=stamp, netRub=net,
                creditRub=str(Decimal(debit)+Decimal(net)), debitRub=debit)


def pair(n, a, b=None, ticker='TATN'):
    return dict(number=n, ticker=ticker, samples={'2':a, '5':a if b is None else b})


class MonthlySelection(unittest.TestCase):
    def test_moscow_boundary(self):
        late = trade('900', stamp='2026-05-31T21:00:00+00:00')
        self.assertEqual(local_day(late['closed']), JUNE)
        self.assertIsNone(score([trade()]*4+[late], date.min, JUNE))
        self.assertEqual(score([trade()]*5+[late], date.min, JUNE), Fraction(4,500))
        with self.assertRaises(ValueError):
            local_day('2026-06-01T05:00:00')

    def test_rolling_boundary_and_freeze(self):
        r = pair(8, [trade(stamp='2026-03-03T00:00:00+03:00')]*5)
        self.assertIn('TATN', schedule([r], 'rolling90')[6])
        self.assertFalse(schedule([r], 'rolling90')[7])
        self.assertIn('TATN', schedule([r], 'fixed')[11])
        later = pair(4, [trade('40', stamp='2026-07-31T20:59:00+00:00')]*5)
        current = schedule([r,later], 'expanding')
        self.assertEqual(current[7]['TATN']['number'], 8)
        self.assertEqual(current[8]['TATN']['number'], 4)
        self.assertEqual(schedule([r,later], 'fixed')[8]['TATN']['number'], 8)

    def test_best_does_not_shrink_investment(self):
        h = [trade('0.0001','100.05')]*4+[trade('10','300.20')]
        self.assertEqual(score(h, date.min, JUNE), Fraction(4,7004000))
        self.assertIsNone(score([trade('0')]*4+[trade('5')], date.min, JUNE))

    def test_both_delays_must_qualify(self):
        a = [trade()]*5
        self.assertFalse(winners([pair(8,a,a[:-1])], JUNE))
        self.assertFalse(winners([pair(8,a,[trade('-1')]*5)], JUNE))
        invalid = pair(8,a)
        del invalid['samples']['5']
        with self.assertRaises(ValueError):
            winners([invalid], JUNE)
        with self.assertRaises(ValueError):
            winners([pair(1,a),pair(1,a)], JUNE)

    def test_rank_by_worse_delay_then_smaller_number(self):
        weak, med, big = ([trade(str(v))]*5 for v in (1,2,3))
        rows = [pair(1, weak, big),pair(9, med, med),pair(6, big, med),pair(5,weak,ticker='PHOR')]
        self.assertEqual(winners(rows, JUNE),winners(rows[::-1], JUNE))
        self.assertEqual(winners(rows, JUNE)['TATN'],dict(number=6,afterBestBp=160))
        self.assertEqual(winners(rows, JUNE)['PHOR']['number'],5)

    def test_reject_invalid_cash(self):
        for bad in [dict(creditRub='200'), dict(netRub='NaN'), dict(debitRub='0'),
                    dict(entered='2026-06-04T13:00:00+03:00')]:
            with self.assertRaises(ValueError):
                score([dict(trade(),**bad)]*5, date.min, JUNE)

    def test_bind_all_rules_without_mutation(self):
        groups = {'strategies':[dict(number=5, replayRevision='v', modes={'VTBR':'long','TATN':'long'}),
                                dict(number=6, replayRevision='w', modes={'VTBR':'long'})]}
        before = copy.deepcopy(groups)
        decisions = {m:{} for m in range(6,12)}
        decisions[7]['VTBR'] = dict(number=5)
        decisions[8]['VTBR'] = dict(number=6)
        bound = apply_schedule(groups,decisions)
        self.assertEqual(groups,before)
        self.assertEqual([s['studyMonths'] for s in bound['strategies']], [{'VTBR':[7],'TATN':[]},{'VTBR':[8]}])
        with self.assertRaises(ValueError):
            apply_schedule(bound,decisions)
        decisions[6]['SBER'] = dict(number=5)
        with self.assertRaises(ValueError):
            apply_schedule(groups,decisions)
        del decisions[6]
        with self.assertRaises(ValueError):
            apply_schedule(groups,decisions)


if __name__ == '__main__':
    unittest.main()
