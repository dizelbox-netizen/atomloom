import unittest
from datetime import date,timedelta
from tools.formula_search.rv5_labels import WalkForward, Feature, Outcome


def train(base=.04, stress=.003, n=12, target=.03):
    model = WalkForward(['B','A'], target)
    for i in range(n):
        day = (date(2025,1,1) + timedelta(days=i)).isoformat()
        events = [(Feature(s, 630+m*15, 5), Outcome(base, stress))
                  for s in ('B','A') for m in range(8)]
        model.settle(day, events)
    return model


class WalkTest(unittest.TestCase):
    def test_later_ticks_and_duplicate_day(self):
        model = train()
        first = Feature('A',630,5)
        picks,_=model.select('2025-02-01',[first])
        more,_=model.select('2025-02-01',[Feature('B',645,5),first])
        self.assertEqual(more, picks)
        self.assertEqual(set(picks),{'target','expectation','resilient'})
        model.settle('2025-02-01', [(first,Outcome(-1.,-1.))])
        self.assertEqual(picks['expectation'].symbol, 'A')
        with self.assertRaises(ValueError):model.select('2025-02-01',[first])
        with self.assertRaises(ValueError):model.settle('2025-01-02',[])

    def test_day_minimum(self):
        model = train(n=11)
        obs = Feature('A',630,5)
        self.assertEqual(model.select('2025-02-01',[obs])[0],{})
        with self.assertRaises(ValueError):
            model.settle('2025-02-01',[(obs,Outcome(.03,.02))]*2)

    def test_no_trade_is_missing(self):
        model = train(stress=None)
        picks,_=model.select('2025-02-01',[Feature('A',630,5)])
        self.assertEqual(set(picks),{'target','expectation'})
        self.assertIsNone(picks['expectation'].stress)

    def test_tie_and_target(self):
        features=[Feature(s,630,5) for s in ['A','B']]
        picks,_=train(base=.035,target=.04).select('2025-02-01',features)
        self.assertEqual(set(picks),{'expectation','resilient'})
        self.assertEqual(picks['expectation'].symbol,'B')

    def test_illiquid_or_unseen_regime(self):
        model=train()
        picks,_=model.select('2025-02-01',[Feature('B',630,1),Feature('A',645,8)])
        self.assertFalse(picks)

    def test_exact_window(self):
        model=train(n=43)
        self.assertEqual(len(model.history['A']),42)
        self.assertEqual(model.history['A'][0].day,'2025-01-02')
        obs=Feature('A',630,5)
        picks,_=model.select('2025-04-01',[obs])
        self.assertEqual(picks['expectation'].base.days,42)

    def test_no_cross_ticker_contamination(self):
        model=train()
        a=Feature('A',630,5)
        b=Feature('B',630,5)
        for j in range(12):
            model.settle(f'2025-02-{j+1:02}',[(Feature('A',630+k*15,5),Outcome(-.1,-.1)) for k in range(8)])
        self.assertFalse(model.select('2025-03-01',[a])[0])
        self.assertIn('resilient',model.select('2025-03-01',[b])[0])


if __name__=='__main__':
    unittest.main()
