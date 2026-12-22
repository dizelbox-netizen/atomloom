import unittest
from datetime import date
from decimal import Decimal as D

from tools.formula_search.leader_dividends import accrual, match_events, table_events, tbank_events


class TestDividendReview(unittest.TestCase):
    def test_agreement_is_strict(self):
        event=(date(2025,4,25),date(2025,4,28),D('46.65'))
        self.assertEqual(list(match_events([event,event],[event])),[event])
        for other in ((date(2025,4,24),event[1],event[2]),
                      (event[0],date(2025,4,29),event[2]),(*event[:2],D('46.66'))):
            self.assertFalse(list(match_events([event],[other])))
        self.assertFalse(list(match_events([event],[event,(*event[:2],D('10'))])))

    def test_exclude_estimates_other_classes_and_foreign_currency(self):
        post='''{"reestr":"2025-04-28","status":"ready","dividend":{"value":46.65,"currency":"RUB"},"lastBuyDate":"2025-04-25"}'''
        self.assertEqual(len(list(tbank_events(post))),1)
        self.assertFalse(list(tbank_events(post.replace('ready','future')+post.replace('RUB','USD'))))
        page='''<tr><td>Выплаченные дивиденды</td></tr>
        <tr><td>NVTK</td><td>25.04.2025</td><td>28.04.2025</td><td>год</td><td>46,65 ₽</td></tr>'''
        self.assertEqual(list(table_events(page,'NVTK')),list(tbank_events(post)))
        self.assertFalse(list(table_events(page,'NVTKP')))
        self.assertFalse(list(table_events(page.replace('Выплаченные','Ожидаемые'),'NVTK')))

    def test_carry_quantity_is_required(self):
        trade=dict(ticker='NVTK',shares='39',entry='2025-04-25',exit='2025-04-28',decisionDay='2025-04-28')
        amount=D('46.65')
        self.assertEqual(accrual(trade,'2025-04-25',amount),D('1819.35'))
        self.assertEqual(accrual(trade,'2025-04-28',amount),0)
        self.assertEqual(accrual(trade,'2025-04-24',amount),0)
        with self.assertRaises(ValueError):accrual(dict(trade,decisionDay=trade['entry']),'2025-04-25',amount)
        with self.assertRaises(ValueError):accrual(dict(trade,shares=''),'2025-04-25',amount)
        with self.assertRaises(ValueError):
            accrual(dict(trade,ticker='PLZL',entry='2025-03-26'),'2025-04-25',amount)


if __name__=='__main__':unittest.main()
