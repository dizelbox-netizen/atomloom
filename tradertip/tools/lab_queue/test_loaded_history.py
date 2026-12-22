import unittest

from tools.lab_queue.window_preflight import inspect_loaded_history


class LoadedHistoryTests(unittest.TestCase):
    def setUp(self):
        self.rows = []
        for sym, counts in [('A', [3, 3]), ('B', [2])]:
            for day, today, last in [('a', 2, 1), ('b', 0, 0), ('c', 3, 2), ('d', 1, 1)]:
                b = sum(counts)
                self.rows.append(dict(day=day, ticker=sym, priorSessions=len(counts),
                                      before=b, throughEntry=b+last, today=today,
                                      closed='true' if today == 0 else 'false'))
                counts = (counts + [today])[-2:]

    def check(self, rows, needed=4):
        return inspect_loaded_history(rows, list('abcd'), ['A', 'B'], needed, 2, 3)

    def test_different_prefixes_and_certified_pause(self):
        r = self.check(reversed(self.rows))
        self.assertEqual((r['eligible'], r['certifiedClosed'], r['minimumPriorBars']), (6, 2, 2))
        self.assertEqual(r['missingAtLast'], {'a': {'B': 1}})
        self.assertEqual(r['missingAtFirst'], {'a': {'B': 1}, 'c': {'A': 1, 'B': 1}})

    def test_missing_close_is_not_a_confirmed_holiday(self):
        self.rows[1]['closed'] = 'false'
        r = self.check(self.rows, 1)
        self.assertEqual(r['noClose'], {'b': ['A']})
        self.assertEqual(r['certifiedClosed'], 1)
        self.assertEqual(r['missingAtFirst'], {})

    def test_tampered_counts_and_resets(self):
        for i, values in [(1, {'today': 1}), (4, {'priorSessions': 0}),
                          (0, {'throughEntry': 9}), (6, {'priorSessions': 1}),
                          (7, {'before': 4, 'throughEntry': 5}), (0, {'closed': 'yes'}),
                          (2, {'before': 3, 'throughEntry': 4})]:
            rows = self.rows.copy()
            rows[i] = dict(rows[i], **values)
            with self.subTest(i=i, values=values), self.assertRaises(ValueError):
                self.check(rows)

    def test_fails_closed_on_calendar_change(self):
        for rows in [[], self.rows[:-1], self.rows + self.rows[:1],
                     self.rows[:-1] + [dict(self.rows[-1], ticker='X')]]:
            with self.assertRaises(ValueError):
                self.check(rows)
        with self.assertRaises(ValueError):
            self.check(self.rows, 0)

    def test_no_later_bar_can_complete_an_earlier_window(self):
        before = self.check(self.rows)['missingAtFirst']
        self.rows[-1]['today'] = 3
        self.rows[-1]['throughEntry'] += 2
        self.assertEqual(before, self.check(self.rows)['missingAtFirst'])
