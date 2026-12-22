"""Fail closed on history changes, competing prices, and unearned dividends."""
from copy import deepcopy
from pathlib import Path
import sys
import unittest
from unittest.mock import patch

sys.path.insert(0,str(Path(__file__).resolve().parents[4]))
from tools.lab_queue.compact_receipts.extended import plan, portfolio


class HistoryCases(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.key,cls.sample=next(iter(plan.cohort().items()))
        cls.extension=plan.selection(plan.DATA/'plans','extended',cls.key)

    def test_no_suffix_or_rule_drift(self):
        source=deepcopy(self.sample)
        result=plan.extend(self.sample,'extended',self.extension)
        self.assertEqual(result['Request']['Days'][-len(source['Request']['Days']):],source['Request']['Days'])
        self.assertEqual(result['Cases'],source['Cases'])
        self.assertEqual(self.sample,source)

    def test_forbid_duplicate_date_or_missing_reserve(self):
        for field,value in [('reserved',8),('retain',181),('perTicker',False),
                            ('prefix',[self.sample['Request']['Days'][0]])]:
            with self.subTest(field=field),self.assertRaises(ValueError):
                plan.extend(self.sample,'extended',dict(self.extension,**{field:value}))

    def test_no_competing_candle(self):
        group=deepcopy(self.sample)
        days=group['Request']['Days']
        extra,_=plan.amendments(group['Request'])
        day=next(d for d in days if (d['day'],'OZON') in extra)
        day['candles']['OZON']='1'*64
        with self.assertRaisesRegex(ValueError,'Conflicting candle'):
            plan.extend(group,'absences',self.extension)

    def test_no_late_supplements_or_lost_certificates(self):
        actual=plan.certificate
        for mode in ('late','removed','revision'):
            def corrupt(path,pin):
                doc=actual(path,pin)
                if pin==plan.ABS and mode=='late':
                    doc['days']['2026-02-18']={'OZON':'8'*64}
                if pin==plan.ABS and mode=='removed':
                    doc['days'].clear()
                if pin==plan.BASIS and mode=='revision':
                    doc['Factor']+=1
                return doc
            with self.subTest(mode=mode),patch.object(plan,'certificate',corrupt),self.assertRaises(ValueError):
                plan.amendments(self.sample['Request'])

    def test_dividend_requires_opening_shares(self):
        def day(date,symbol,units,amount):
            row=dict(state='OPEN_POSITION' if units else 'COMPLETE',residualShares=units,
                     residualTicker=symbol,dividendNetRub=amount)
            return dict(day=date,scenarios={s:{arm:row for arm in portfolio.SIDES} for s in portfolio.PROFIT})
        a=day('2026-01-10','AAA',4,'0')
        b=day('2026-01-11','',0,'7')
        events={'events':[dict(ticker='AAA',exDay='2026-01-11',amountRub='1.75')]}
        with patch.object(portfolio,'certificate',return_value=events):
            portfolio.income(dict(days=[a,b]),self.sample['Request'])
            with self.assertRaisesRegex(ValueError,'Dividend'):
                portfolio.income(dict(days=[b]),self.sample['Request'])

    def test_cohorts_cover_verified_history_once(self):
        initial=portfolio.jobs(plan.DATA)
        remaining=portfolio.jobs(plan.DATA,remaining=True)
        self.assertEqual(tuple(initial),plan.FIRST)
        self.assertEqual(len(remaining),46)
        self.assertEqual(list(remaining),sorted(remaining,key=int))
        self.assertFalse(initial.keys() & remaining.keys())
        expected={c['Number'] for group in plan.cohort().values() for c in group['Cases']}
        self.assertEqual(initial.keys()|remaining.keys(),expected)

    def test_no_missing_first_member_or_changed_protocol(self):
        with self.assertRaisesRegex(ValueError,'Missing depth'):
            portfolio.members(plan.DATA,{str(n):{} for n in range(50)},True)
        all_cases=dict.fromkeys([*plan.FIRST,*map(str,range(46))])
        with patch.object(portfolio,'REMAINING_PROTOCOL','0'*64):
            with self.assertRaisesRegex(ValueError,'Changed follow-up'):
                portfolio.members(plan.DATA,all_cases,True)


if __name__=='__main__':
    unittest.main()
