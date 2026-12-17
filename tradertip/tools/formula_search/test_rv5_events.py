import itertools
import json
from pathlib import Path
import unittest

from rv5_events import exact_event, BEFORE, COUNT, FLAG
from rv5_quality import defer_quality
from rv5_windows import guarded_entry

EVIDENCE = Path(__file__).resolve().parents[2] / 'docs/ui-audit/evidence'


class EventWindowTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        source = json.loads((EVIDENCE / 'rv5-gates-2026-12-16/reference.json').read_bytes())
        cls.rules = {r['name']: guarded_entry(r['entry']) for r in source['rules']}

    def test_known_pairs_only(self):
        cards = json.loads((EVIDENCE / 'rv5-kernel-2026-12-17/rv5-events-192.json').read_bytes())
        by_name = {c['title'].split()[0]: c for c in cards}
        for key, guarded in self.rules.items():
            with self.subTest(key=key):
                if not 25 <= int(key[-3:]) <= 32:
                    with self.assertRaises(ValueError):
                        exact_event(guarded)
                    continue
                revised = exact_event(guarded)
                self.assertIn(FLAG, revised)
                self.assertNotIn('okcorr0', revised)
                self.assertEqual(defer_quality(revised), exact_event(defer_quality(guarded)))
                self.assertEqual(defer_quality(revised), by_name[key]['entryFormula'])
                with self.assertRaises(ValueError):
                    exact_event(revised)

    def test_indicators_and_boundaries(self):
        for a, b in itertools.product([0, 1], repeat=2):
            self.assertEqual(a * b, int(a > 0 and b > 0))
        for i in range(57):
            for j in range(57):
                # The second feature comes from the preceding bar.
                x, y = [1] * 57, [1] * 57
                x[i], y[j] = 0, 0
                pairs = list(zip(x[1:], y[:-1]))
                reference = sum(a*b for a, b in pairs)
                self.assertEqual(reference, sum(a > 0 and b > 0 for a, b in pairs))
                self.assertEqual(reference == 56, i == 0 and j == 56)

    def test_wrong_offsets_and_malformed_windows(self):
        entry = self.rules['RV5-028']
        for bad in (None, 3, '', entry[:-1], entry + ')(', entry + entry, entry.replace(BEFORE, ''),
                    entry.replace('lag(okcorr1,1)', 'lag(okcorr1,2)'),
                    entry.replace('lag(corrvalue1*', 'lag(corrvalue0*'),
                    entry.replace(COUNT, COUNT.replace('56', '55')),
                    entry.replace('std(vr,34)', 'std(vr,33)'),
                    entry.replace('let(b,corrvalue0,', 'let(b,rr,'),
                    entry.replace('let(rr,', 'let(rr,' + '0+' * 2048)):
            with self.assertRaises(ValueError):
                exact_event(bad)

    def test_budget_boundary(self):
        entry = self.rules['RV5-028']
        delta = len(exact_event(entry)) - len(entry)
        self.assertLessEqual(delta, 0)
        at_limit = entry.replace('let(rr,', 'let(rr,' + ' ' * (4096 - len(entry)))
        self.assertEqual(len(exact_event(at_limit)), 4096 + delta)
        with self.assertRaises(ValueError):
            exact_event(at_limit.replace('let(rr,', 'let(rr, '))


if __name__ == '__main__':
    unittest.main()
