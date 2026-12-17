import unittest
from dispersion import defined_reversion
from rv5_quality import defer_quality, identity


class FormulaVariants(unittest.TestCase):
    z = '((bars.close-median(bars.close,21))/(1.4826*mad(bars.close,21)))'
    travel = 'sumw(abs(bars.close-lag(bars.close,1)),21)'
    efficiency = f'(abs(bars.close-lag(bars.close,21))/{travel})'
    cond = f'(clock.hour_msk >= 11 and clock.hour_msk <= 17) and {efficiency} <= 0.2 and '
    entry = cond + z + ' <= -2.0'

    def test_flat_prices_fail_both_filters(self):
        safe = defined_reversion(self.entry)
        self.assertIn(f'when({self.travel}>0,{self.efficiency},1) <= 0.2', safe)
        self.assertTrue(safe.endswith(f'when(mad(bars.close,21)>0,{self.z},0) <= -2.0'))
        with self.assertRaises(ValueError):
            defined_reversion(safe)

    def test_direction_and_score_use_the_same_scale(self):
        z = self.z
        entry = f'signal(when({self.cond}abs({z}) >= 2.0, bounded(0.0-sign_value({z})*bounded(abs({z})/5.0,0.25,1.0),-1.0,1.0), 0.0))'
        safe = defined_reversion(entry)
        self.assertEqual(safe.count('when(mad(bars.close,21)>0,'), 3)
        self.assertIn('>= 2.0, bounded(0.0-sign_value(', safe)

    def test_unrelated_or_unsafe_conditions(self):
        for expr in (self.entry.replace('0.2 and', '1 and'), self.entry.replace('<= -2.0', '<= -0.0'),
                     self.entry.replace('and', 'or'), self.entry.replace(',21)', ',513)'),
                     self.entry.replace('median(bars.close,21)', 'median(bars.close,13)'),
                     self.entry.replace('mad(bars.close,21)', 'mad(bars.close,13)'),
                     'x'*4000+self.entry, 'bars.close>bars.open'):
            with self.subTest(expr=expr[:30]), self.assertRaises(ValueError):
                defined_reversion(expr)

    def test_filters(self):
        for n in (16, 24):
            last = f'quality>0.0005 and (rc<{n} or rs>=0),bounded((quality-0.0005)/0.03,0,1),0)'
            old = 'signal(when(filter and ' + last + ')'
            new = defer_quality(old)
            self.assertEqual(new, 'signal(when(filter,when(' + last + ',0))')
            for invalid in (new, old.replace('0.0005', '0.0001'), old.replace(f'rc<{n}', 'rc<15'),
                            old + '+0', old + old, old.replace('/0.03', '/0.04')):
                with self.assertRaises(ValueError):
                    defer_quality(invalid)

    def test_protocol_identity(self):
        req = dict(Rules={}, Days=['day'], Policy={}, warmupSessions=2, ArchiveRoot='private')
        self.assertEqual(identity(req), identity(dict(req, ArchiveRoot='relocated')))
        for key in ('Rules', 'Days', 'Policy', 'warmupSessions'):
            self.assertNotEqual(identity(req), identity(dict(req, **{key: 'changed'})))


if __name__ == '__main__':
    unittest.main()
