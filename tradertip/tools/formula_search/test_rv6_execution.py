from decimal import Decimal as D
import unittest

from tools.formula_search.rv6 import variants
from tools.formula_search.rv6_execution import Minute, attempt, lock_state, quote, resting_price


def bar(price='100', high='100', low='100', last='100', size=4000):
    return Minute(*map(D, (price, high, low, last)), size)


def clock(m):
    return '2026-05-15T%02d:%02d:00+03:00' % divmod(m, 60)


class ExitTest(unittest.TestCase):
    def setUp(self):
        self.fills = [dict(Entry=True, Buy=True, Price='100', Shares=40, Tick=D('0.01'), Lot=10,
                           SourceMinute=clock(631), KnownAt=clock(632)),
                      dict(EligibleAt=clock(661), Price='99', Shares=20),
                      dict(EligibleAt=clock(661), Price='98', Shares=20)]
        self.tape = {631:bar(high='104'),632:bar(high='101',last='100.95'),634:bar('101','101.1','100','101')}

    def test_price_boundary(self):
        self.assertEqual(lock_state(*map(D, ['100','101','100.99','.01','.001','.01'])), 'triggered')
        self.assertEqual(lock_state(*map(D, ['100','101','100.99','.01','.00099','.01'])), 'below_floor')
        self.assertEqual(lock_state(*map(D, ['100','101','101','.01','.009','.01'])), 'armed')
        self.assertEqual(lock_state(*map(D, ['100','100.99','100.80','.01','.006','.01'])), 'waiting')

    def test_entry_minute_excluded(self):
        del self.tape[632]
        self.tape[634]=bar("100.80","100.90","100.70","100.85")
        self.assertEqual(attempt(self.fills,self.tape,1,D('.01'))['trigger'],-1)

    def test_lag_and_priority(self):
        answer=attempt(self.fills,self.tape,1,D('.01'))
        self.assertEqual((answer['trigger'],answer['offerMinute'],answer['sold']),(633,634,40))
        self.assertEqual(attempt(self.fills,self.tape,2,D('.01'))['outcome'],'no_price')
        self.fills[1]['EligibleAt']=clock(635)
        self.assertEqual(attempt(self.fills,self.tape,1,D('.01'))['outcome'],'formula_priority')
        self.fills[1]['EligibleAt']=clock(634)
        self.assertEqual(attempt(self.fills,self.tape,1,D('.01'))['outcome'],'no_trigger')

    def test_declining_price_does_not_guarantee_execution(self):
        self.tape[634]=bar('100.95','101','100','100.95')
        self.tape[635]=bar('102','103','101','102')
        answer=attempt(self.fills,self.tape,1,D('.01'))
        self.assertEqual(answer['outcome'],'no_price')
        self.assertEqual(answer['change'],0)

    def test_partial_and_lots(self):
        self.tape[634]=bar('101','101','100','100.9',397)
        answer=attempt(self.fills,self.tape,1,D('.01'))
        self.assertEqual(answer['sold'],10)
        self.assertEqual(answer['change'], (answer['limit']-98)*10*D('.9995'))
        self.tape[634]=bar('101','101','100','100.9',199)
        self.assertEqual(attempt(self.fills,self.tape,1,D('.01'))['outcome'],'no_lot')

    def test_sale_could_cut_off_winner(self):
        self.fills[1]['Price']='105'
        self.fills[2]['Price']='106'
        self.assertLess(attempt(self.fills,self.tape,1,D('.01'))['change'],0)

    def test_rounding(self):
        self.assertEqual(quote(D(100),D('.05'),1,True),D('100.10'))
        self.assertEqual(quote(D(100),D('.05'),1,False),D('99.90'))

    def test_passive_limit(self):
        x=dict(EligibleAt=clock(631),SourceMinute=clock(632),Tick=D('.01'),Lot=10,Buy=True,RestingLimitRub='99.70')
        series={629:bar(),631:bar(low='99.63'),632:bar(low='99.62')}
        self.assertEqual(resting_price(x,series,1),D('99.70'))
        series[631]=bar(low='99.61')
        with self.assertRaisesRegex(ValueError,'earlier'):resting_price(x,series,1)
        x.update(Buy=False,RestingLimitRub='100.30')
        series[632]=bar(high='100.39')
        self.assertEqual(resting_price(x,series,1),D('100.30'))
        x['SourceMinute']=clock(646)
        with self.assertRaisesRegex(ValueError,'window'):resting_price(x,series,1)

    def test_formulas(self):
        plans=variants()
        self.assertEqual(len(set(s.entry for s in plans)),4)
        self.assertEqual(len(set(s.exit for s in plans)),1)
        for s in plans:
            self.assertIn('lag(median(bars.volume,34),1)',s.entry)
            self.assertLessEqual(len(s.entry),4096)
            self.assertNotIn('position.',s.entry)


if __name__=='__main__':
    unittest.main()
