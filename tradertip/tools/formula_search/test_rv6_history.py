import unittest
from decimal import Decimal as D
from types import SimpleNamespace

from tools.formula_search.rv6_history import (
    Minute, Offer, decisions, finish_pending, passive_limit, quantity, read_legacy,
    reset_reason, roundtrip, select,
)


def bar(p, v=10000):
    x=D(p)
    return Minute(x,x,x,x,v)


def offer(name='A', at=630, side=1, weight=.9, lot=1):
    return Offer(name,at,side,weight,D('100'),lot,D('.01'))


class HistoryTest(unittest.TestCase):
    def test_never_pick_by_future_fill(self):
        offers={630:[offer('B',weight=.4),offer('A')]}
        tapes={'B':{631:bar(100)},'A':{632:bar(98)}}
        self.assertIsNone(select(offers,tapes,1,True,False))
        self.assertEqual(select(offers,tapes,2,True,False)[0].symbol,'A')

    def test_original_order_on_tie(self):
        offers={630:[offer('B'),offer('A')]}
        tapes={s:{631:bar(100)} for s in 'AB'}
        self.assertEqual(select(offers,tapes,1,False,False)[0].symbol,'B')

    def test_budget_uses_fees_and_whole_lots(self):
        self.assertEqual(quantity(D(100),D('.0005'),10),490)
        self.assertEqual(quantity(D(100),D('.0005'),10,399),10)
        self.assertEqual(quantity(D(100),D('.0005'),10,199),0)

    def test_limit_requires_a_cross_and_expires(self):
        first=offer()
        self.assertEqual(passive_limit(first),D('99.70'))
        orders={630:[first],645:[offer('B',645)],660:[offer('B',660)]}
        tapes={'A':{631:bar('99.63'),646:bar(97)},'B':{646:bar(97),661:bar(97)}}
        chosen,t,px,q=select(orders,tapes,1,False,True)
        self.assertEqual((chosen.symbol,t,px),('B',661,D('99.70')))
        tapes['A'][645]=bar(98)
        self.assertEqual(select(orders,tapes,1,False,True)[1],645)

    def test_confirmed_age_not_signal_time(self):
        tape={m:bar(100) for m in range(631,830)}
        r=roundtrip({630:[offer()]},{'A':tape},1,False,False)
        self.assertEqual((r['entry'],r['exitAt']),(631,826))

    def test_delayed_partial_fills(self):
        tape={632:bar(100,200),644:bar(103),646:bar(103),647:bar(104,120),648:bar(102,80)}
        r=roundtrip({630:[offer()]},{'A':tape},2,False,False)
        self.assertEqual(r['exits'],[(647,D('103.85'),6),(648,D('101.85'),4)])
        self.assertEqual(r['gross'],D('29.10'))
        self.assertEqual(r['net'],r['gross']-D('2.03190'))

    def test_short_is_not_long(self):
        orders={630:[offer(side=-1)]}
        tapes={'A':{631:bar(100,200),644:bar(96),646:bar(95,200)}}
        self.assertIsNone(roundtrip(orders,tapes,1,False,False))
        r=roundtrip(orders,tapes,1,True,False)
        self.assertEqual((r['price'],r['exits']), (D('99.93'),[(646,D('95.07'),10)]))
        self.assertEqual(r['net'],D('47.625'))

    def test_incomplete_exit_and_next_session(self):
        tape={631:bar(100,100),644:bar(96),646:bar(95,80)}
        r=roundtrip({630:[offer()]},{'A':tape},1,False,False)
        self.assertEqual((r['qty'],r['residual'],r['net']),(5,1,None))
        left,executions=finish_pending(r,{600:bar(98,19)},1)
        self.assertEqual((left,executions),(r,[]))
        closed,executions=finish_pending(r,{600:bar(98,19),603:bar(98,20)},1)
        self.assertEqual(executions,[(603,D('97.93'),1)])
        self.assertEqual(closed['net'],closed['gross']-closed['fees'])
        self.assertEqual(r['residual'],1)

    def test_legacy_sequence_and_fractional_volume(self):
        day='2021-03-02'
        line=b'2021-03-02T10:01:00+03:00\t90\t91\t89\t90\t103.000000\tother\n'
        self.assertEqual(read_legacy(day,line)[601].volume,103)
        for bad in (line+line,line.replace(b'103.0',b'103.1'),line.replace(b'89',b'91'),
                    line.replace(b'+03',b'+02'),line.replace(b'103',b'-1')):
            with self.assertRaises(ValueError):
                read_legacy(day,bad)

    def test_gap_and_scale_reset_do_not_depend_on_close(self):
        past=[SimpleNamespace(day='2022-02-25',close=100)]
        self.assertEqual('gap',reset_reason(SimpleNamespace(day='2022-03-24',open=98),past))
        self.assertEqual('scale',reset_reason(SimpleNamespace(day='2022-02-26',open=5),past))
        self.assertEqual('',reset_reason(SimpleNamespace(day='2022-02-26',open=97),past))

    def test_exact_warmup_and_causal_prefix(self):
        quiet=SimpleNamespace(at=615,volume=100,close=100,spread=lambda:.002)
        event=SimpleNamespace(at=630,volume=300,close=100,spread=lambda:.012)
        seen=[]
        def check(bars,code):
            seen.append((len(bars),bars[-1].at,code))
            return 1
        generated=list(decisions('A',[event,quiet],[quiet]*34,1,D('.01'),check))
        self.assertEqual(seen,[(35,630,'01')])
        self.assertEqual(len(generated),1)


if __name__=='__main__':
    unittest.main()

