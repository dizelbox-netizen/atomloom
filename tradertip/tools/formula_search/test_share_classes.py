from decimal import Decimal as D
from unittest import TestCase

if __package__:
    from . import share_classes as m
else:
    import share_classes as m


def bar(p, volume=10000):
    return p, p, volume


def setup(pair='SBER'):
    return {pair: {659: bar(100), 714: bar(100), 719: bar(101.2)},
            pair+'P': {659: bar(100), 714: bar(99.8), 719: bar(100)}}


PICK = (720, 'SBER', 'SBERP', 0.012)
TERMS = dict(Lot=10, Tick='0.05')


class PairSignals(TestCase):
    def test_no_future_or_incomplete_last_print(self):
        source = setup()
        initial = m.picks(source, m.PAIRS)
        self.assertEqual(initial['leader'][2], 'SBER')
        self.assertEqual(initial['protected'][2], 'SBERP')
        source['SBERP'][720] = bar(85)
        source['SBER'][720] = bar(150)
        self.assertEqual(initial, m.picks(source, m.PAIRS))
        for t in source:
            for i in (659,714,719):
                changed = setup()
                changed[t][i] = bar(100,0)
                self.assertEqual(m.picks(changed, m.PAIRS), {})
                del changed[t][i]
                self.assertEqual(m.picks(changed, m.PAIRS), {})

    def test_inclusive_thresholds(self):
        source = setup()
        source['SBER'][719] = bar(100.6)
        source['SBERP'][719] = bar(99.6)
        self.assertIn('laggard', m.picks(source, m.PAIRS))
        source['SBERP'][719] = bar(99.601)
        self.assertFalse(m.picks(source, m.PAIRS))
        source['SBERP'][719] = bar(99.499)
        self.assertFalse(m.picks(source, m.PAIRS))
        source['SBERP'][719] = bar(99.5)
        self.assertIn('laggard', m.picks(source, m.PAIRS))
        source['SBERP'][714] = bar(100)
        source['SBERP'][719] = bar(100.1)
        source['SBER'][719] = bar(101.1)
        self.assertIn('confirmed', m.picks(source, m.PAIRS))
        source['SBERP'][719] = bar(100.099)
        self.assertEqual(set(m.picks(source, m.PAIRS)), {'laggard'})

    def test_rank_then_tie_then_separate_confirmation(self):
        source = {**setup(), **setup('BANE')}
        self.assertEqual(m.picks(source, reversed_pairs())['laggard'][1], 'BANE')
        source['SBER'][719] = bar(102)
        source['SBERP'][714] = bar(100.1)
        chosen = m.picks(source, m.PAIRS)
        self.assertEqual(chosen['laggard'][1], 'SBER')
        self.assertEqual(chosen['confirmed'][1], 'BANE')
        self.assertEqual(chosen['leader'][1], 'BANE')

    def test_open_stalls_future_fills_without_hiding_signals(self):
        from collections import Counter
        source = setup()
        source['SBERP'][722] = bar(100)
        observed = Counter()
        groups = m.simulate(['a','b'], lambda _: source, {'all':m.PAIRS}, {}, 'historical', observed=observed)
        self.assertEqual(observed['all','confirmed'], 2)
        self.assertEqual([e['state'] for e in groups['all','confirmed',1,2]], ['open'])
        self.assertEqual([e['state'] for e in groups['all','confirmed',1,5]], ['missingEntry']*2)


def reversed_pairs():
    return tuple(reversed(m.PAIRS))


class PairFills(TestCase):
    def test_lot_volume_fee_and_cash(self):
        def run(cash, size, cost=1):
            return m.trade({722:bar(100,size),782:bar(100,200),783:bar(100)},
                           PICK, False, 2, cost, TERMS, D(cash))
        self.assertEqual(run(1_000_000,199)['state'],'noLot')
        self.assertEqual(run(10_000,500)['state'],'noLot')
        r = run(1_000_000,500)
        self.assertEqual((r['qty'],r['sales'],r['gross']),(20,'782/10,783/10',0))
        self.assertEqual(r['net'],20*(D('99.90')*D('.9995')-D('100.10')*D('1.0005')))
        self.assertLess(run(1_000_000,500,2)['net'],r['net'])
        self.assertEqual(run(1_000_000,100000)['qty'],490)
        self.assertEqual(run(100_000,100000)['qty'],40)

    def test_missing_and_unfinished(self):
        self.assertEqual(m.trade({}, PICK, False, 2, 1, TERMS, m.START)['state'],'missingEntry')
        r = m.trade({722:bar(100,400),1119:bar(101,200),1120:bar(100)}, PICK, False, 2, 1, TERMS, m.START)
        self.assertEqual((r['state'],r['remaining']),('open',10))
        self.assertNotIn('net',r)
        with self.assertRaises(ValueError):
            m.trade({}, PICK, False, 2, 1, dict(TERMS,Lot=0), m.START)

    def test_trail_requires_net_peak_and_later_fill(self):
        source = {722:bar(100),724:bar(101.5),729:bar(101.1),730:bar(102),732:bar(100.1),782:bar(104)}
        r = m.trade(source, PICK, True, 2, 1, TERMS, m.START)
        self.assertEqual((r['reason'],r['exitSignal'],r['sales']),('trail',730,'732/490'))
        self.assertLess(r['net'],0)
        source[724],source[729] = bar(100.6),bar(100.2)
        r = m.trade(source, PICK, True, 2, 1, TERMS, m.START)
        self.assertEqual((r['reason'],r['exitSignal']),('time',780))

    def test_stop_uses_only_post_fill_closed_prices(self):
        source = {724:bar(98),725:bar(100),729:bar(99),735:bar(98)}
        r = m.trade(source, PICK, True, 5, 1, None, m.START)
        self.assertEqual((r['reason'],r['exitSignal'],r['sales']),('stop',730,'735/1'))
        self.assertEqual(r['gross'],-200)
        self.assertLess(r['net'],r['gross'])

    def test_summary_does_not_realize_leftovers(self):
        rows = [dict(state='closed', net=D(n), gross=D(n+1), reason='time') for n in (1,2,3,4,5,-1)]
        rows.append(dict(state='open'))
        r = m.summarize(rows,'minute')
        self.assertEqual((r['closed'],r['open'],r['net'],r['withoutFive']),(6,1,14,-1))
