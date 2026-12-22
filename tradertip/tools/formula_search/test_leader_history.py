import unittest
from decimal import Decimal as D

from tools.formula_search.leader_history import Account, Board, Tape, pick, exit_reason
from tools.formula_search.leader_exit import proposals
from tools.formula_search.rv6_execution import Minute


def row(value, volume=20000):
    x = D(value)
    return Minute(x, x, x, x, volume)


def sample(ticker='SBER', end='101', future='100', lot=1):
    data={i:row('100') for i in range(600,870)}
    data[869]=row(end)
    data[872]=row(future)
    return Tape(ticker, data, Board(lot,D('.01')))


class LeaderHistoryTest(unittest.TestCase):
    def test_exit_timing(self):
        self.assertIsNone(exit_reason('positive',False,1050,D('-.001'),D(0)))
        self.assertEqual(exit_reason('positive',False,1065,D(0),D(0)), 'no_profit')
        self.assertIsNone(exit_reason('positive',False,1080,D(0),D(0)))
        self.assertEqual(exit_reason('protected',False,1080,D('.001'),D('.005')), 'giveback')
        self.assertIsNone(exit_reason('protected',False,1065,D('.00101'),D('.005')))
        self.assertEqual(exit_reason('positive',True,840,D('.001'),D('.001')), 'deadline')
        self.assertEqual(exit_reason('carry',False,975,D('.014'),D('.02')), 'trail')
        self.assertEqual(exit_reason('day',False,975,D('-.015'),D(0)), 'stop')

    def test_choose_without_looking_at_fill(self):
        a=sample('LKOH','101','60')
        b=sample('T','100.5','200')
        self.assertEqual(b.leader(),D('.005'))
        self.assertEqual(a.leader(),sample('LKOH','101','350').leader())
        a.rows[872]=row('60',0)
        self.assertIs(pick({'LKOH':a,'T':b},1),a)
        state=Account('test','carry',2,1,True)
        state.step('2025-04-04',{'LKOH':a,'T':b},a)
        self.assertFalse(state.fills)
        self.assertEqual(state.stats['entryMinuteAbsent'],1)
        self.assertIs(pick({'X':sample('X','110',lot=1000),'T':b},1),b)
        self.assertIsNone(Tape('X',{k:v for k,v in a.rows.items() if not 630<=k<645},a.board).leader())

    def test_partial_exit_prevents_reentry_until_settled(self):
        stock=sample()
        stock.rows[872]=row('100',100)
        stock.rows[1067]=row('100',60)
        state=Account('test','day',2,1,True)
        state.step('2025-04-04',{'SBER':stock},stock)
        self.assertEqual(state.qty,2)
        next_tape=Tape('SBER',{880:row('101',40)},stock.board)
        state.step('2025-04-07',{'SBER':next_tape},stock)
        self.assertEqual(state.stats['occupied'],1)
        self.assertEqual(state.qty,0)
        self.assertEqual(state.trades[0]['parts'],2)
        self.assertEqual(state.trades[0]['days'],3)
        self.assertEqual(state.trades[0]['exitMinute'],880)
        self.assertEqual(len(state.fills),3)

    def test_split_preserves_notional(self):
        state=Account('test','carry',2,1,True)
        state.enter('2025-03-26',Tape('PLZL',{872:row('200',20)},Board(1,D('0.5'),D(10))))
        self.assertEqual(state.qty,1)
        stock=Tape('PLZL',{839:row('200'),842:row('200')},Board(1,D('.2')))
        state.step('2025-03-27',{'PLZL':stock},None)
        self.assertEqual(state.fills[-1][5],10)
        self.assertTrue(-10<state.trades[0]['netRub']<0)
        self.assertEqual(state.stats['split'],1)

    def test_only_exit_changes(self):
        rules=dict(proposals(['SBER','LKOH']))
        self.assertEqual(list(rules),['day','carry','positive','protected'])
        self.assertEqual(len({r['entryFormula'] for r in rules.values()}),1)
        self.assertEqual(len({r['exitFormula'] for r in rules.values()}),4)
        self.assertTrue(all(r['exitFormula'].startswith('position.net_return<=-0.015') for r in rules.values()))


if __name__=='__main__':
    unittest.main()
