import unittest
from decimal import Decimal as D
from tools.formula_search.late_history import LateAccount, MODES, score, choose
from tools.formula_search.leader_history import Board, Tape
from tools.formula_search.test_leader_history import row
from tools.formula_search.late_leader import proposals


def tape(mid='101', last='101.2525', fill='90', symbol='T'):
    rows = {i: row('100') for i in range(600, 1065)}
    rows.update({869:row(mid), 1064:row(last), 1067:row(fill)})
    return Tape(symbol, rows, Board(1, D('.01')))


class LateTest(unittest.TestCase):
    def test_decisions_use_only_closed_intervals(self):
        self.assertEqual(list(dict(proposals(['T','SBER']))), list(MODES))
        for mode in MODES:
            self.assertIsNone(score(
                Tape('T', {i:v for i,v in tape().rows.items() if not 900<=i<915}, tape().board), mode))
            self.assertEqual(score(tape(fill='50'),mode),score(tape(fill='500'),mode))
        self.assertEqual(score(tape(), 'confirm'), D('.01'))
        self.assertIsNone(score(tape(last='101.2524'), 'confirm'))
        self.assertEqual(score(tape(mid='99'), 'fresh'), D('.012525'))
        self.assertIsNone(score(tape(mid='99'), 'delay'))

    def test_switch_and_rejection(self):
        top, other = tape('103','102'), tape('101','105',symbol='SBER')
        panel={'T':top,'SBER':other}
        self.assertIs(choose(panel,'delay',1),top)
        self.assertIs(choose(panel,'confirm',1),other)
        self.assertIs(choose(panel,'fresh',1),other)
        top.rows.pop(1067)
        account=LateAccount('h1','delay',2,1)
        account.step('2026-01-12',panel,choose(panel,'delay',1))
        self.assertFalse(account.fills)
        self.assertEqual(account.stats['entryMinuteAbsent'],1)

    def test_sell_before_next_purchase(self):
        first=tape(fill='100')
        account=LateAccount('h1','delay',2,1)
        account.step('2026-01-12',{'T':first},first)
        self.assertEqual(account.fills[0][1],1067)
        account.step('2026-01-13',{'T':first},first)
        self.assertEqual([f[1] for f in account.fills],[1067,842,1067])
        self.assertEqual(account.trades[0]['method'],'delay')
