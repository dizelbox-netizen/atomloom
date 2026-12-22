"""Boundary tests for the compact RV5 conditions on the archived strategy set."""
from copy import deepcopy
from itertools import product
from pathlib import Path
import sys
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parents[4]))
from tools.lab_queue.compact_receipts.window_guard.extended import (
    GROUP, PAIRED, corrected, inputs, incident)


class Extended(unittest.TestCase):
    def test_fixed_cohort(self):
        plans = list(inputs())
        self.assertEqual(tuple(n for n,*_ in plans), GROUP)
        for n,job,_,revised in plans:
            entry = revised['Cases'][0]['Rules']['entryFormula']
            if n in PAIRED:
                self.assertIn('sumw(lag(oka,1)*okb,56)==56',entry)
                self.assertIn('when(ch*lag(ch,1)>0,1,0)',entry)
                self.assertIn('lag(when(oka>0,corr(rr,vr,34),0)',entry)
                self.assertIn('when(okb>0,corr(vr,lag(vr,1),21),0)',entry)
                if n=='9179':
                    self.assertIn('abs(lag(tod,12)-765)<=135',entry)
                    self.assertIn('let(x,za,let(y,zb,',entry)
            else:
                self.assertIn('sumw(okstat,56)==56',entry)
            self.assertEqual(entry.count('lag(ready,'),1)
            self.assertEqual(entry.count('when(ready>0'),1)
            with self.assertRaises(ValueError):
                corrected(n,entry)

    def test_integer_mask(self):
        for a,b in product(range(34), repeat=2):
            self.assertEqual(a>0 and b>0, a*b>0)
        for minute in range(1440):
            self.assertEqual(630 <= minute <= 900, abs(minute-765)<=135)
        for x in (-999,-3,-1e-12,-0.,0.,1e-12,3,999):
            self.assertEqual(x>0, min(3,max(-3,x))>0)

    def test_extrema(self):
        for a,b in product((-1.,0.,1e-12,1e-9,1.,3.5,5.),repeat=2):
            self.assertEqual(min(a,b)>1e-9, a>1e-9 and b>1e-9)
            self.assertEqual(max(abs(a),abs(b))<=3.5, abs(a)<=3.5 and abs(b)<=3.5)
        for width in (9,13):
            for i,j in product(range(width),repeat=2):
                a,b = [1]*width,[1]*width
                a[i],b[j] = 0,-1
                self.assertEqual(min(min(a),min(b)),min(map(min,a,b)))

    def test_only_matched_incidents(self):
        def both(status):
            return {'scenarios':{k:{'formula':{'state':status}} for k in ('base','double-cost-delay')}}
        days = [both('COMPLETE'),both('MISSING_DATA')]
        row = {'Result':{'days':days}}
        for s in days[1]['scenarios'].values():
            s['formula']['reason']='XYZ — Undefined correlation in a constant window'
        self.assertEqual(incident(row),1)
        for k in ('base','double-cost-delay'):
            changed=deepcopy(row)
            changed['Result']['days'][1]['scenarios'][k]['formula']['reason']='Different failure'
            self.assertIsNone(incident(changed))
        self.assertIsNone(incident({'Result':{'days':days[:1]}}))


if __name__=='__main__':
    unittest.main()
