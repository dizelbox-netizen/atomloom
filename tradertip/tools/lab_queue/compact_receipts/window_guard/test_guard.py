from collections import Counter
from copy import deepcopy
from pathlib import Path
import sys
import unittest

sys.path.insert(0,str(Path(__file__).resolve().parents[4]))
from tools.lab_queue.compact_receipts.window_guard.expressions import candidate, shifted
from tools.lab_queue.compact_receipts.window_guard.replay import tests as plans, SHIFTED


class GuardTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.items=plans()

    @staticmethod
    def entry(plan):
        return plan['Cases'][0]['Rules']['entryFormula']

    def test_exact_scope(self):
        self.assertEqual(len(self.items),64)
        self.assertEqual({n for n,j in self.items.items() if 'repaired' in j},SHIFTED)
        self.assertEqual(Counter(k for jobs in self.items.values() for k in jobs),
                         dict(incident=64,previous=64,baseline=64,active=15,repeated=15,reference=20,
                              repaired=7,before=7))

    def test_only_entry_changes(self):
        for jobs in self.items.values():
            for key1,key2 in (('baseline','previous'),('baseline','before'),('active','repeated')):
                if key2 not in jobs:
                    continue
                old,new=jobs[key1],deepcopy(jobs[key2])
                self.assertNotEqual(self.entry(old),self.entry(new))
                new['Cases'][0]['Rules']['entryFormula']=self.entry(old)
                self.assertEqual(old,new)

    def test_unknown_rules_and_offsets_are_rejected(self):
        rv5=self.entry(self.items['9228']['baseline'])
        t=self.entry(self.items['3941']['baseline'])
        for text in ('signal(0)',candidate(rv5),rv5.replace(',13)',',12)'),
                     t.replace('lag(corr(rr,lag(rr,1),34),1)','lag(corr(rr,lag(rr,1),34),7)')):
            with self.assertRaises(ValueError):
                candidate(text)
        with self.assertRaises(ValueError):
            shifted(rv5)

    def test_current_and_training_eligibility(self):
        for n,jobs in self.items.items():
            guarded=self.entry(jobs.get('repaired',jobs['incident']))
            if int(n)>9000:
                self.assertIn('let(ready,when(sumw(okstat,56)==56',guarded)
                self.assertIn('lag(ready,',guarded)
                self.assertIn('when(ready>0',guarded)
                if 'lag(safestat,13)' in guarded:
                    self.assertIn('sumw(lag(okstat,13),56)==56',guarded)
            else:
                self.assertIn('when(lag(okinput,4)>0 and lag(tod,4)',guarded)
                self.assertIn('when(okinput>0 and tod>=630',guarded)
            if n in SHIFTED:
                self.assertNotIn('lag(corr(',guarded)
                self.assertIn('corr(lag(rr,1),lag(rr,2),34)',guarded)


if __name__=='__main__':
    unittest.main()
