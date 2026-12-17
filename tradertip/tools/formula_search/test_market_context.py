import unittest
import numpy as np
from decimal import Decimal as D
import market_context as m


def data():
    rng = np.random.default_rng(7)
    rows = rng.random((18,11))
    rows[:,0]=60
    rows[:,1]=1e7+rows[:,1]*1e8
    rows[:,2:6]=(rows[:,2:6]-.5)/20
    return rows


class ModelTest(unittest.TestCase):
    def test_market_is_symmetric(self):
        rows=data()
        base=m.design(780,rows)
        np.testing.assert_allclose(base,m.design(780,rows[::-1])[::-1])
        moved=rows.copy()
        moved[1:,5]+=.01
        after=m.design(780,moved)
        k=len(m.LOCAL)
        np.testing.assert_equal(base[0,:k],after[0,:k])
        self.assertFalse(np.array_equal(base[0,k:],after[0,k:]))
        with self.assertRaises(ValueError):
            m.design(780,rows[:14])

    def test_expanding_training(self):
        from datetime import date,timedelta
        fit=m.Training()
        days=[(date(2024,1,1)+timedelta(days=n)).isoformat() for n in range(100)]
        inputs=m.design(660,data())
        labels=np.asarray([inputs[:,2]*.9,inputs[:,2]]).T
        for d in days:
            fit.update(d,660,inputs,labels)
        self.assertEqual(fit.count,1800)
        with self.assertRaises(ValueError):
            fit.fit(2024,False)
        model=fit.fit(2025,True)
        before=model.predict('2025-01-03',inputs)
        with self.assertRaises(ValueError):
            model.predict(days[0],inputs)
        fit.update('2025-01-03',660,inputs,-labels)
        np.testing.assert_array_equal(before,model.predict('2025-01-03',inputs))
        with self.assertRaises(ValueError):
            fit.update('2025-01-03',660,inputs,labels)

    def test_eligibility_is_independent_of_outcomes(self):
        result=m.choices(['B','A'],[100,100],[.006,.004],[.0061,.0061])
        self.assertEqual(result,dict(turnover=1,local=0,market=1,market_margin=1))
        x=m.design(900,data())
        labels=np.full((len(x),2),np.nan)
        fit=m.Training()
        fit.update('2021-02-01',900,x,labels)
        self.assertEqual((fit.count,fit.slots),(0,0))
        labels[:4,:]=.01
        fit.update('2021-02-02',900,x,labels)
        self.assertEqual((fit.count,fit.slots),(4,1))
        self.assertAlmostEqual(fit.cross[0],.01)


class ExecutionTest(unittest.TestCase):
    term={'Lot':10,'Tick':'0.05','Issue':''}
    tape={662:(D('100'),D(10000)),752:(D('101'),D(2000)),754:(D('102'),D(10000))}

    def test_lots_and_expenses(self):
        r=m.execute(660,self.tape,self.term,D(1000000),1,2)
        self.assertEqual(r['state'],'closed')
        self.assertEqual(r['shares'],490)
        self.assertEqual([f[1] for f in r['fills']],[490,-100,-390])
        self.assertEqual([f[3] for f in r['fills']],[D('100.10'),D('100.90'),D('101.90')])
        self.assertEqual(r['net'],100*D('100.90')+390*D('101.9')-490*D('100.1')-r['fees'])
        self.assertLess(r['net'],r['gross'])

    def test_missing_quotes(self):
        self.assertEqual(m.execute(660,self.tape,self.term,D(1e6),1,5)['state'],'missing_entry')
        self.assertEqual(m.execute(660,self.tape,None,D(1e6),2,2)['state'],'missing_terms')
        self.assertEqual(m.execute(660,self.tape,self.term,D(100),1,2)['state'],'no_size')
        quote={662:self.tape[662],752:self.tape[752],1130:self.tape[754]}
        r=m.execute(660,quote,self.term,D(1e6),1,2)
        self.assertEqual((r['state'],r['remaining']),('open',390))

if __name__=='__main__':
    unittest.main()
