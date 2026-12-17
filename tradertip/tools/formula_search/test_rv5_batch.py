"""Regression checks for the offline, shared RV5 diagnostics."""
import unittest
import numpy as np
from tools.formula_search.rv5_batch import Batch, series


class TestScan(unittest.TestCase):
    def setUp(self):
        self.close=np.array([10.,14.,12.,15.,10.,9.,17.,18.])
        self.feeds={'bars.close':self.close,'bars.open':self.close-1}

    def test_local_names_do_not_alias_between_cards(self):
        graph=Batch({'one':'signal(let(x,bars.close,lag(x,1)))',
                     'two':'signal(let(x,bars.open,lag(x,1)))'},['x'])
        r=graph.calculate(self.feeds)
        np.testing.assert_array_equal(r['one']['score'][1:],self.close[:-1])
        np.testing.assert_array_equal(r['two']['score'][1:],self.close[:-1]-1)

    def test_shared_math_with_distinct_bindings(self):
        graph=Batch({'one':'signal(let(a,median(bars.close,3),a+1))',
                     'two':'signal(let(b,median(bars.close,3),b+2))'},[])
        self.assertEqual(sum(op=='median' for op,args,v in graph.graph),1)
        self.assertLess(len(graph.graph),graph.requested)
        r=graph.calculate(self.feeds)
        np.testing.assert_array_equal(r['one']['score']+1,r['two']['score'])

    def test_visible_prefix_is_independent_of_future_bars(self):
        expr='signal(let(x,lag(sma(bars.close,3),1),let(y,sumw(x,2),when(y>20 and bars.open>0,y,0))))'
        graph=Batch({'a':expr},['x','y'])
        short=graph.calculate(self.feeds)['a']
        longer=graph.calculate({k:np.append(v,[1.e8,1e-5,1e-9]) for k,v in self.feeds.items()})['a']
        for key in short:
            np.testing.assert_array_equal(short[key],longer[key][:len(self.close)])

    def test_population_deviation_and_interpolated_quantile(self):
        v=np.array([1.,4.,3.,2.,4.,5.])
        np.testing.assert_allclose(series('std',v,4.)[3:],[np.std(v[i:i+4]) for i in range(3)])
        np.testing.assert_allclose(series('quantile',v,4.,.9)[3:],[3.7,4,4.7])
        self.assertTrue(np.isnan(series('median',v,9.)).all())

    def test_missing_history_is_not_a_zero(self):
        v=np.array([np.nan,1.,2.,3.,np.nan,4.,5.])
        for name in ('sumw','median','std','high','low'):
            np.testing.assert_array_equal(np.isnan(series(name,v,2.)),[True,True,False,False,True,True,False])
        np.testing.assert_array_equal(series('sumw',v,2.)[[2,3,6]],[3,5,9])

    def test_inputs_unchanged_across_calculations(self):
        graph=Batch({'one':'signal(let(x,low(bars.close,3),max(x,bars.open)))'},['x'])
        initial=self.close.copy()
        r=graph.calculate(self.feeds)
        graph.calculate({'bars.close':self.close*2,'bars.open':self.close*2-1})
        np.testing.assert_array_equal(initial,self.close)
        np.testing.assert_array_equal(graph.calculate(self.feeds)['one']['score'],r['one']['score'])

    def test_invalid_or_unsupported_formula_fails_closed(self):
        for text in ('signal(bars.future)','signal(x)','signal(position.net_return)',
                     'signal(let(a,1,let(a,2,a)))','signal(__import__("sys"))',
                     'signal(corr(bars.close,bars.open,3))','signal(bars.close[0])',
                     'signal(when(ready,1,0))','signal(when(1,1,0,z=1))','signal(True)'):
            with self.subTest(expr=text),self.assertRaises(ValueError):
                Batch({'one':text},[])

    def test_lags_and_inputs_must_be_valid(self):
        for width in ('0','-1','2.5','4097'):
            with self.assertRaises(ValueError):
                Batch({'one':'signal(lag(bars.close,'+width+'))'},[]).calculate(self.feeds)
        graph=Batch({'one':'signal(bars.close)'},[])
        for bad in ({'bars.close':[1,np.nan]}, {'bars.close':[1,2],'bars.open':[1]}):
            with self.assertRaises(ValueError):
                graph.calculate(bad)


if __name__=='__main__':
    unittest.main()
