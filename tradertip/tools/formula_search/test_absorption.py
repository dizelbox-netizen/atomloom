import unittest
from tools.formula_search.absorption import proposals


class TestAbsorption(unittest.TestCase):
    def test_symbol_format_and_uniqueness(self):
        for symbols in ("GAZP", [], ["LKOH"], ["T", "T"], ["T", 'X")'], ["T", "sber"], ["T", ""]):
            with self.subTest(symbols=symbols), self.assertRaises(ValueError):
                list(proposals(symbols))

    def test_comparison_changes_one_factor_at_a_time(self):
        cases = dict(proposals(["X5", "SBER"]))
        self.assertEqual(list(cases), ["now_fixed", "now_trail", "wait_fixed", "wait_trail"])
        for c in cases.values():
            self.assertEqual(c["universeFormula"], 'bars(15, "X5", "SBER")')
            self.assertIn("position.net_return<=-0.01", c["exitFormula"])
            self.assertTrue(c["entryFormula"].startswith("signal(bounded("))
            self.assertIn("lag(sma(bars.volume,4),1)", c["entryFormula"])
        for start in ["now", "wait"]:
            def entry(exit_kind):
                return cases[start+"_"+exit_kind]["entryFormula"]
            self.assertEqual(entry("trail"), entry("fixed"))
            self.assertEqual("lag(turn,1)" in entry("fixed"), start == "wait")
        for end in ["fixed", "trail"]:
            expr = cases["now_"+end]["exitFormula"]
            self.assertEqual(expr, cases["wait_"+end]["exitFormula"])
            self.assertEqual("position.peak_net_return" in expr, end == "trail")


if __name__ == "__main__":
    unittest.main()
