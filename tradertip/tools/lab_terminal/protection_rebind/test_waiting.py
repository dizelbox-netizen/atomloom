"""Verify the conditional comparison rejects altered timing or cash."""
from pathlib import Path
from runpy import run_path
from copy import deepcopy
import unittest

lib=run_path(str(Path(__file__).with_name('waiting.py')))


class Overlaps(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.data=lib['inputs']()

    def test_controls(self):
        rows,summary=lib['calculate'](*self.data)
        self.assertEqual(len(rows),46)
        self.assertEqual(len({(r['ticker'],r['strategy'],r['opened']) for r in rows}),39)
        self.assertEqual([sum(v[k] for v in summary) for k in ('better','worse','equal')],[21,23,2])
        self.assertEqual(sum(v['delta']>0 for v in summary),2)
        self.assertTrue(all(v['remainingGap']>0 for v in summary))

    def test_invalid(self):
        for table,field,value in [(0,'total','0'),(1,'shares','0'),(2,'attempt','999'),(3,'protected','0')]:
            changed=deepcopy(self.data)
            changed[table][0][field]=value
            with self.subTest(field=field),self.assertRaises(ValueError):
                lib['calculate'](*changed)

    def test_overlap_next(self):
        data=deepcopy(self.data)
        w=data[2][0]
        i=next(i for i,r in enumerate(data[0]) if lib['buy'](w)==lib['buy'](r))
        r=data[0][i]
        r['formulaClosed']=w['formulaClosed']=data[0][i+1]['opened']
        with self.assertRaises(ValueError):
            lib['calculate'](*data)


if __name__=='__main__':
    unittest.main()
