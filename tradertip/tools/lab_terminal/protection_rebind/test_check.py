"""Negative controls for the saved evidence, independent of the file manifest."""
from copy import deepcopy
import json
from pathlib import Path
from runpy import run_path
import unittest

checks=run_path(str(Path(__file__).with_name('check.py')))


class Evidence(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.reports={k:json.loads((checks['doc']/(k+'.json')).read_bytes()) for k in ('checks','review')}

    def reject(self,name,edits):
        for case,phase,field,value in edits:
            with self.subTest(case=case,field=field):
                altered=deepcopy(self.reports[name])
                row=altered['cases'][case][phase]
                self.assertNotEqual(row[field],value)
                row[field]=value
                with self.assertRaises(ValueError):
                    checks['validate'](altered,name)

    def test_restored(self):
        self.reject('checks',[
            ('near/restart',1,'Lookups',1),('near/restart',1,'DayReads',0),
            ('near/restart',1,'Verified',False),('near/restart',0,'Link',False),
            ('near/cold-manual',1,'Sent',3),('far/cold-rebuy',1,'Cancels',1),
            ('near/cold-other-entry',2,'Active',False),('far/cold-missing-link',1,'Link',True),
            ('near/cold-broken-fills',2,'Frozen',False),('near/cold-buy-fee',1,'Lookups',2),
            ('near/cold-snapshot-account',1,'Cancels',1),('near/cold-lookup-qty',1,'Sent',3),
            ('near/cold-partial-race',1,'NewFilled',3),('near/cold-full',2,'Sent',3),
            ('stop/cold-missing-link',1,'NewLimit',97.9),('near/cold-new-delay',1,'NewActive',False),
            ('near/cold-new-partial',2,'Cash',10000),('near/cold-new-lost',3,'Frozen',False),
            ('near/cold-new-lost',1,'Closed','formula'),('near/cold-new-lost',2,'LocalQty',0),
            ('near/cold-new-lost',2,'MissingResponse',False)])

    def test_notification(self):
        self.reject('review',[
            ('near/cold-new-reject',1,'Review',0),('near/cold-new-expire',3,'Review',0),
            ('near/cold-new-partial-expire',2,'Review',5),('near/cold-new-partial-expire',3,'PnL',1),
            ('near/cold-new-stop-expire',3,'Review',3),('near/cold-new-stop-expire',3,'StopFilled',5),
            ('near/cold-new-stop-expire',3,'Closed','formula'),('near/cold-new-partial',1,'Review',3),
            ('near/cold-new-lost',2,'Review',5),('near/cold-reminder-unwritable',1,'Cancels',1),
            ('near/cold-reminder-unwritable',2,'Review',5)])

    def test_provenance(self):
        for name,data in self.reports.items():
            with self.assertRaises(ValueError):
                checks['validate'](dict(data,installed=True),name)
            with self.assertRaises(ValueError):
                checks['validate'](dict(data,network=True),name)
            with self.assertRaises(ValueError):
                checks['validate'](dict(data,runs=1),name)
            short=deepcopy(data)
            short['cases']['near/restart'].pop()
            with self.assertRaises(ValueError):
                checks['validate'](short,name)
            del short['cases']['near/restart']
            with self.assertRaises(ValueError):
                checks['validate'](short,name)

    def test_same_decisions(self):
        a,b=(self.reports[k]['cases'] for k in ('checks','review'))
        checks['compare'](a,b)
        altered=deepcopy(b)
        altered['near/restart'][1]['Cash']+=1e-9
        with self.assertRaises(ValueError):
            checks['compare'](a,altered)


if __name__=='__main__':
    unittest.main()
