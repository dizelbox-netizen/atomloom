"""Time boundaries, chain integrity and negative controls for the weekly join."""
import copy
import gzip
from hashlib import sha256
import io
import json
from pathlib import Path
import sys
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parent))
from receipts import BUDGET, FILLS, MIN, SUMMARY, apply_patch, clock, frame
from receipt_windows import classify, eligible
from orders import bind, load


class Timing(unittest.TestCase):
    def test_intersection(self):
        def check(a, b, segments=((0, MIN),), cycles=((0, MIN),), stop=MIN):
            calendar = [dict(From=x, To=y, State='eligible') for x, y in segments]
            return eligible(0, stop, a, b, cycles, calendar)
        self.assertEqual(check(0, BUDGET-1), 'possible')
        self.assertEqual(check(0, BUDGET), 'timeout')
        self.assertEqual(check(MIN-1, MIN), 'late')
        self.assertEqual(check(1, 5, stop=5), 'late')
        self.assertEqual(check(1, 5, ((0, 5),)), 'calendar')
        self.assertEqual(check(1, 5, ((6, 9),), ((0, 6),)), 'possible')
        self.assertEqual(check(1, 5, ((6, 9),), ((0, 5),)), 'calendar')
        self.assertEqual(check(1, 5, cycles=((1, 2), (3, 6))), 'unlinked')
        with self.assertRaises(ValueError):
            check(1, 5, cycles=((0, 8), (1, 5)))
        with self.assertRaises(ValueError):
            check(5, 4)

    def test_early_empty(self):
        truth = (4, 2, 9)
        empty = (1, 2, 'EMPTY', None, 'possible')
        usable = (5, 7, 'NORMALIZED', truth, 'possible')
        self.assertEqual(classify([empty, empty], truth), ('empty', None))
        self.assertEqual(classify([usable, empty], truth), ('received', (5, 7)))
        self.assertEqual(classify([], truth), ('no_request', None))
        with self.assertRaises(ValueError):
            classify([usable], (4, 2, 8))

    def test_delta(self):
        p = dict(Drop=1, Keep=1, Append=[3], Nil=False)
        self.assertEqual(apply_patch([1, 2], p), [2, 3])
        for change in (dict(Nil=True), dict(Drop=2), dict(Keep=-1)):
            with self.subTest(change=change), self.assertRaises(ValueError):
                apply_patch([1, 2], dict(p, **change))

    def test_frame(self):
        payload = gzip.compress(b'test', mtime=0)
        data = len(payload).to_bytes(4, 'big') + payload + sha256(payload).digest()
        self.assertEqual(frame(io.BytesIO(data), len(data))[1], b'test')
        for bad in (data[:-1], data[:-1]+bytes([data[-1]^1]), bytes(4)+data[4:]):
            with self.assertRaises(ValueError):
                frame(io.BytesIO(bad), len(bad))


class Sale(unittest.TestCase):
    def test_controls(self):
        row = json.loads(FILLS.read_bytes())['rows'][4]
        trace = clock['readgz'](SUMMARY)['positions'][4]
        inputs = load()
        bind(row, trace, *inputs)
        for case in ('account', 'price', 'quantity', 'identity', 'book', 'future', 'double', 'missing',
                     'inverted', 'fee', 'holding', 'intent'):
            b, s, f = copy.deepcopy(inputs)
            for sale in b:
                if case == 'account':
                    sale['accountSHA256'] = ''
                if case == 'price':
                    sale['request']['limit'] += 1
                if case == 'quantity':
                    sale['request']['shares'] += 1
                if case == 'identity':
                    sale['brokerOrderSHA256'] = ''
                if case == 'book':
                    sale['quote']['Book']['Depth'] = 2
                if case == 'future':
                    sale['quote']['At'] = sale['responseAt']
                if case == 'inverted':
                    sale['responseAt'] = sale['quote']['At']
            if case == 'double':
                b *= 2
            if case == 'missing':
                s.clear()
            if case == 'intent':
                s.reverse()
            for x in f:
                if case == 'fee':
                    x['fee'] += 1
                if case == 'holding':
                    x['shares'] += 1
            with self.subTest(case=case), self.assertRaises(ValueError):
                bind(row, trace, b, s, f)


if __name__ == '__main__':
    unittest.main()
