from contextlib import redirect_stdout, redirect_stderr
from copy import deepcopy
from io import StringIO
from pathlib import Path
import json
import sys
import unittest

sys.path.insert(0,str(Path(__file__).resolve().parent))
import monitor
from status import SOURCE
from test_status import position, sample


class Monitor(unittest.TestCase):
    def setUp(self):
        self.state=dict(schema='local-execution-status-v1',readOnly=True,environment='SANDBOX',
                        manual=False,executionAuthorized=False,engineAvailable=True,sourceSHA256=SOURCE,
                        restrictions=[],totalRestrictions=0,truncated=False)
        self.cfg=dict(environment='SANDBOX',proactive=True,manual=False,profitLockAvailable=True,
                      formulaTiming=True,trading=dict(protection=dict(rescueMode='adaptive',
                      priceBand=.01,sessionPriceBand=.02,lockEnabled=True,rebuyEnabled=True)))
        self.view=dict(positions=[],orders=[])
        self.orders=dict(manual=False,tradeOn=True,marketOpen=False,labFormulaTrading=True,pending=[],
                         cycle=dict(state='waiting',stage='closed_market'),
                         decisionAudit=dict(state='recording',missedCycles=0,session='PRIVATE_MARKER'),
                         recordedHistory=dict(status='ready',readOnly=True,recoveryBlocked=False,legacyRecords=0,
                                              beyondCheckpointBytes=0,rows=[dict(orderId='PRIVATE_MARKER')]))
        self.api={'execution/status':self.state,'settings':self.cfg,'agent/positions':self.view,'orders':self.orders}
        self.queries=[]

    def fetch(self,key):
        self.queries.append(key)
        return deepcopy(self.api[key])

    def add(self,code):
        self.state['restrictions'].append(dict(scope='PRIVATE_MARKER',code=code))
        self.state['totalRestrictions']+=1

    def run_case(self):
        out=StringIO()
        with redirect_stdout(out),redirect_stderr(out):
            rc=monitor.main(['--json'],self.fetch)
        self.assertNotIn('PRIVATE_MARKER',out.getvalue())
        return rc,json.loads(out.getvalue()) if rc!=2 else None

    def test_closed(self):
        for reason in ('SESSION_SCHEDULE_CLOSED','PROACTIVE_BUDGET_BLOCKED'):
            self.add(reason)
        rc,v=self.run_case()
        self.assertEqual(rc,0)
        self.assertEqual(v['state'],'no_exposure')
        self.assertTrue(v['entryBudgetBlocked'] and v['protectionConfigured'])
        self.assertIsNone(v['coveragePercent'])
        self.assertEqual(self.queries,['execution/status','settings','agent/positions','orders',
                                       'agent/positions','execution/status','settings'])

    def test_reconciliation_first(self):
        for code in monitor.ALARMS:
            with self.subTest(reason=code):
                self.add(code)
                rc,v=self.run_case()
                self.assertEqual((rc,v['state']),(1,'reconcile'))
                self.assertIn(code,v['alerts'])
                self.assertNotIn('Сейчас нет открытых',monitor.message(v))
                self.assertNotIn('PRIVATE_MARKER',monitor.message(v))

    def test_with_orders(self):
        self.view.update(orders=[dict(id='PRIVATE_MARKER')])
        rc,v=self.run_case()
        self.assertEqual((rc,v['state'],v['workingOrders']),(0,'working_orders',1))
        self.orders['pending']=[dict(id='PRIVATE_MARKER')]
        rc,v=self.run_case()
        self.assertEqual((rc,v['pending'],v['notices']),(1,1,['waiting']))

    def test_settings(self):
        for name,value in [('rescueMode','recovery'),('priceBand',0),('sessionPriceBand',0),
                           ('rebuyEnabled',False),('lockEnabled',False)]:
            p=self.cfg['trading']['protection']
            old=p[name]
            p[name]=value
            self.cfg['proactive']=True
            self.assertEqual(self.run_case()[0],2)
            self.cfg['proactive']=False
            rc,v=self.run_case()
            self.assertEqual((rc,v['notices']),(1,['disabled']))
            p[name]=old

    def test_engine_off_manual(self):
        self.orders.update(tradeOn=False,manual=True)
        self.state['manual']=self.cfg['manual']=True
        rc,v=self.run_case()
        self.assertEqual((rc,v['notices']),(1,['engine_off','manual']))

    def test_incomplete_history(self):
        self.state.update(totalRestrictions=101,truncated=True)
        self.orders['recordedHistory']['recoveryBlocked']=True
        self.orders['decisionAudit']['missedCycles']=1
        rc,v=self.run_case()
        self.assertEqual((rc,v['notices']),(1,['truncated','history','journal']))

    def test_legacy_holding(self):
        self.view['positions']=[position()]
        self.orders.update(marketOpen=True,cycle=dict(state='completed'))
        rc,v=self.run_case()
        self.assertEqual((rc,v['notices']),(1,['unconfirmed']))
        self.add('PROACTIVE_BUDGET_BLOCKED')
        self.assertIn('budget',self.run_case()[1]['notices'])

    def test_partial_or_unpriced(self):
        self.view['positions']=[position()]
        self.orders.update(marketOpen=True,cycle=sample())
        rc,v=self.run_case()
        self.assertEqual((rc,v['state']),(0,'recorded'))
        self.assertIsNone(v['coveragePercent'])
        guard=self.orders['cycle']['labGuard']
        guard.update(minutes=0,priced=0)
        self.assertEqual(self.run_case()[1]['notices'],['unpriced'])
        guard.update(recorded=False,decisionCaptured=False)
        self.assertIn('unconfirmed',self.run_case()[1]['notices'])

    def test_unstable(self):
        for key in ['execution/status','settings','agent/positions']:
            with self.subTest(query=key):
                self.queries.clear()
                def changed(name):
                    d=self.fetch(name)
                    if key==name and self.queries.count(key)>1:
                        if name=='settings':d['trading']['protection']['priceBand']=.05
                        if name=='execution/status':d['manual']=True
                        if name=='agent/positions':d['positions']=[position()]
                    return d
                with self.assertRaises(ValueError):
                    monitor.inspect(changed)

    def test_inconsistent_history_state(self):
        self.state['totalRestrictions']=1
        self.assertEqual(self.run_case()[0],2)
        self.assertEqual(self.queries,['execution/status'])

    def test_refuse_non_sandbox(self):
        self.state['environment']='LIVE'
        self.assertEqual(self.run_case()[0],2)
        self.assertEqual(self.queries,['execution/status'])

    def test_error_redaction(self):
        def broken(_):raise OSError('PRIVATE_MARKER')
        out=StringIO()
        with redirect_stderr(out),redirect_stdout(out):
            self.assertEqual(monitor.main([],broken),2)
        self.assertNotIn('PRIVATE_MARKER',out.getvalue())


if __name__=='__main__':
    unittest.main()
