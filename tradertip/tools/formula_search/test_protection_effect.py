import unittest
from decimal import Decimal as D
from tools.formula_search.protection_effect import compare_closed


def position(**values):
    sample = dict(strategy=5, symbol='A', opened='10:00', decision='09:59', closed='10:05',
                  qty=10, paid='100.01', received='100.03', net='0.02')
    return {**sample, **values}


class ProtectionEffectTests(unittest.TestCase):
    def test_opposite_effect_on_same_entry_and_subsequent_trades(self):
        active = [position(received='101.05', net='1.04'), position(symbol='B', received='97', net='-3.01')]
        result = compare_closed(active, [position()])
        self.assertEqual(result['better'], 1)
        self.assertEqual(result['samePurchaseDelta'], D('1.02'))
        self.assertEqual(result['otherTradesDelta'], D('-3.01'))
        reverse = compare_closed([position()], active)
        self.assertEqual(reverse['worse'], 1)
        self.assertEqual(reverse['otherTradesDelta'], D('3.01'))

    def test_changed_capital_or_signal_is_not_the_same_purchase(self):
        for change in (dict(qty=8), dict(paid='102', net='-1.97'), dict(strategy=7),
                       dict(symbol='B'), dict(opened='10:01'), dict(decision='09:58')):
            with self.subTest(change=change):
                self.assertFalse(compare_closed([position(**change)], [position()])['changes'])

    def test_invalid_rows(self):
        for rows in ([position(), position()], [position(net='-1')], [position(paid='NaN')],
                     [position(qty=0)], [position(qty=1.5)], [position(closed='09:59')]):
            with self.subTest(rows=rows), self.assertRaises(ValueError):
                compare_closed(rows, [])

    def test_empty_and_order_invariance(self):
        self.assertEqual(compare_closed([], [])['samePurchaseDelta'], 0)
        data = [position(), position(symbol='B')]
        result = compare_closed(data, reversed(data))
        self.assertEqual(len(result['changes']), 2)
        self.assertEqual(result['otherTradesDelta'], 0)
