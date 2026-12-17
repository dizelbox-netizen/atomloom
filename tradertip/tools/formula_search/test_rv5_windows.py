import json
import unittest
from pathlib import Path
from unittest.mock import patch

from rv5_windows import guarded_entry
import m15_recovery as recovery
from search import sha, pack

EVIDENCE = Path(__file__).resolve().parents[2] / 'docs/ui-audit/evidence/rv5-gates-2026-12-16'


class WindowsTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        ref = json.loads((EVIDENCE / 'reference.json').read_bytes())
        cls.rules = {r['name']: r['entry'] for r in ref['rules']}

    def test_every_supported_entry(self):
        self.assertEqual(len(self.rules), 72)
        for key, original in self.rules.items():
            with self.subTest(key=key):
                candidate = guarded_entry(original)
                self.assertLessEqual(len(candidate), 4096)
                self.assertEqual(candidate.count('('), candidate.count(')'))
                self.assertEqual(candidate.count('corr('), candidate.count('let(okcorr'))
                self.assertIn('let(ready,when(sumw(', candidate)
                self.assertEqual(original.count(',1424)'), candidate.count(',1424)'))
                self.assertIn('prob>=0.1 and mu>0.0005', candidate)
                with self.assertRaises(ValueError):
                    guarded_entry(candidate)

    def test_nested_offsets_not_ignored(self):
        shifted = guarded_entry(self.rules['RV5-118'])
        self.assertIn('sumw(lag(okcorr0,13),56)==56', shifted)
        paired = guarded_entry(self.rules['RV5-025'])
        self.assertIn('sumw(okcorr0*lag(okcorr1,1),56)==56', paired)
        self.assertIn('sumw(when(vr!=lag(vr,1),1,0),20)', paired)

    def test_unknown_syntax_fails_closed(self):
        x = self.rules['RV5-118']
        for bad in ['', x.replace('std(a,55)', 'std(a,21)'),
                    x.replace('),13),let(b,', '),12),let(b,'),
                    x.replace('corr(abs(rr),vr,21)', 'corr(abs(rr),vr,24)'),
                    x.replace('let(rr,', 'let(notrr,')]:
            with self.subTest(text=bad[:25]), self.assertRaises(ValueError):
                guarded_entry(bad)


class RecoveryTest(unittest.TestCase):
    def test_same_constraints_as_registered_plan(self):
        spec = json.loads((EVIDENCE / 'recovery-plan.json').read_bytes())
        outcomes = json.loads((EVIDENCE / 'recovery-results.json').read_bytes())
        self.assertEqual(outcomes['plan'], sha(pack(spec)))
        self.assertEqual(set(recovery.rules()), set(spec['rules']))
        for name, (entry, leave) in recovery.rules().items():
            pinned = spec['rules'][name]
            self.assertEqual(pinned['rules']['entryFormula'], entry)
            self.assertEqual(pinned['rules']['exitFormula'], leave)
            self.assertEqual(set(pinned['modes'].values()), {'long'})
            self.assertEqual(len(pinned['modes']), 19)
        self.assertFalse(spec['executionAuthorized'] or spec['validatedOOS'])

    def test_refuse_ambiguous_environment(self):
        for name in ('REAL', '', None):
            with patch.object(recovery, 'SEED') as seed, patch.object(recovery, 'offline') as engine:
                seed.read_bytes.return_value = pack({'environment': name})
                with self.assertRaisesRegex(ValueError, 'research account'):
                    recovery.prepare()
                engine.assert_not_called()


if __name__ == '__main__':
    unittest.main()
