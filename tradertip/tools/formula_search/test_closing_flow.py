from copy import deepcopy
import unittest

from closing_flow import formulas, eligible, audit_clock


class ClosingFlowTest(unittest.TestCase):
    def setUp(self):
        self.good={cost:dict(flags=[],metrics={k:dict(From='a',Through='b',Sessions=15,
               NetRub='1',ClosedNetRub='1',Entries=12,Closed=12) for k in ('early2','early5','late2','late5')})
               for cost in ('base','double-cost-delay')}
        self.control=deepcopy(self.good)
        for arm in self.control.values():
            for r in arm['metrics'].values():
                r['NetRub']='0'

    def test_moscow_close(self):
        audit_clock([dict(At='2026-08-01T18:00:00+03:00')])
        for clock in ['18:00:00Z','18:00:00','17:59:00+03:00','18:00:01+03:00','18:00:00.01+03:00']:
            with self.subTest(clock=clock),self.assertRaises(ValueError):
                audit_clock([dict(At='2026-08-01T'+clock)])

    def test_formulas_distinguish_controls_and_exit(self):
        args=['SBER','LKOH']
        liquid=formulas('liquid','timed',args)
        self.assertEqual(liquid['universeFormula'],'bars(15, "SBER", "LKOH")')
        self.assertIn('flow/(flow+1000000000)',liquid['entryFormula'])
        self.assertNotIn('median',liquid['entryFormula'])
        for kind,move in [('lead','move>=0.012'),('bounce','move<=-0.012')]:
            f=formulas(kind,'guarded',args)
            for term in ['tod==1080','lag(tod,31)==615','lag(median(turn,28),4)',move]:
                self.assertIn(term,f['entryFormula'])
            self.assertIn('position.peak_net_return',f['exitFormula'])
            self.assertNotIn('position.peak_net_return',formulas(kind,'timed',args)['exitFormula'])
        for invalid in [[],['SBER','SBER'],['SBER"'],['СБЕР']]:
            with self.assertRaises(ValueError):
                formulas('lead','timed',invalid)

    def test_every_delay_and_cost_matters(self):
        self.assertEqual(eligible(self.good,self.control),[])
        for key,flag in [(dict(Closed=11),'open'),(dict(NetRub=None),'coverage'),(dict(ClosedNetRub='0'),'loss'),
                         (dict(NetRub='0'),'liquidity_control'),(dict(NetRub='-1'),'loss')]:
            sample=deepcopy(self.good)
            sample['base']['metrics']['late5'].update(key)
            self.assertIn(flag,eligible(sample,self.control))
        self.good['double-cost-delay']['flags']=['best_five']
        self.assertEqual(eligible(self.good,self.control),['best_five'])

    def test_missing_and_inconsistent_calendar(self):
        self.good['base']['metrics']['early2']['Sessions']=8
        with self.assertRaises(ValueError):
            eligible(self.good,self.control)
        del self.good['base']['metrics']['early2']
        with self.assertRaises(ValueError):
            eligible(self.good,self.control)
