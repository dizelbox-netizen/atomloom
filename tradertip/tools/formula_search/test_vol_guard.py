import unittest
from tools.formula_search.vol_guard import PAIRS, STD, SCORE, guard


def fixture(x, y, n, h):
    return (f"signal(let(raw,corr({x},{y},{n}),let(sd,{STD},let(z,{SCORE},"
            f"let(valid,when(lag(sd,{h})>0.000000001 and lag(z,{h})>=-3 and bars.volume>0,1,0),"
            "when(sd>0.000000001 and z>=-3 and valid>0,1,0))))))")


class GuardTest(unittest.TestCase):
    def test_guard_preserves_inputs_and_only_gates_invalid_windows(self):
        for x, y, n in PAIRS:
            for h in (8, 12):
                with self.subTest(x=x, y=y, n=n, horizon=h):
                    source = fixture(x, y, n, h)
                    result = guard(source)
                    self.assertEqual(result.count(f"corr({x},{y},{n})"), 1)
                    self.assertIn(f"high({x},{n})>low({x},{n}) and high({y},{n})>low({y},{n})", result)
                    self.assertIn(f",1,0),56)>0,{STD},0)", result)
                    self.assertIn(f"let(z,when(sd>0.000000001,{SCORE},0)", result)
                    self.assertEqual(result[result.index("let(valid,"):], source[source.index("let(valid,"):])
                    with self.assertRaises(ValueError):
                        guard(result)

    def test_unknown_weights_and_weakened_checks_are_rejected(self):
        source = fixture("rng", "body", 34, 8)
        for old, new in [("lag(sd,8)>", "lag(sd,8)>="), ("lag(z,8)", "lag(z,12)"),
                         ("corr(rng,body,34)", "corr(rng,body,55)"), ("std(raw,55)", "std(raw,54)"),
                         ("when(sd>", "when(sd>="), ("valid>0", "raw>0")]:
            with self.subTest(old=old), self.assertRaises(ValueError):
                guard(source.replace(old, new))

