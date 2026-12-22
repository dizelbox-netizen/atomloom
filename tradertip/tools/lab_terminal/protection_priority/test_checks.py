"""Reject altered receipts even before the outer file manifest is checked."""
import copy
import json
from pathlib import Path
import runpy
import unittest

check=runpy.run_path(str(Path(__file__).with_name('check.py')))


class Reports(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.reports={name:json.loads((check['DOC']/(name+'.json')).read_bytes())
                     for name in ('probe','candidate')}

    def test_originals(self):
        for name,obj in self.reports.items():
            self.assertEqual(len(check['checked'](obj,name)),38)

    def test_invalid_execution(self):
        for case,phase,key,value in [
                ('near/expire',0,'Verified',False),
                ('near/expire',0,'NewLimit',0),
                ('near/partial-race',0,'NewFilled',3),
                ('near/full',0,'NewFilled',1),
                ('near/lost',2,'Frozen',False),
                ('near/unread',0,'NewFilled',5),
                ('near/lost-after',0,'Verified',True),
                ('near/thin',0,'Cancels',1),
                ('near/marketable',0,'Cancels',1),
                ('near/restart',1,'Cancels',1),
                ('stop/lost',2,'Suspended',False),
                ('both/cancel',0,'Closed','formula'),
                ('far/full',2,'Cash',10000),
                ('stop/partial-race',1,'PnL',0),
                ('near/wait',2,'Candidates',['formula'])]:
            with self.subTest(case=case,key=key),self.assertRaises(ValueError):
                obj=copy.deepcopy(self.reports['candidate'])
                obj['cases'][case][phase][key]=value
                check['checked'](obj,'candidate')

    def test_missing_or_relabelled(self):
        for name in self.reports:
            with self.assertRaises(ValueError):
                check['checked'](self.reports[name],'candidate' if name=='probe' else 'probe')
            with self.assertRaises(ValueError):
                obj=copy.deepcopy(self.reports[name])
                del obj['cases']['near/early']
                check['checked'](obj,name)


if __name__=='__main__':
    unittest.main()
