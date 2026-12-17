import unittest
from copy import deepcopy
from tools.lab_terminal.attribution import compatible, money


class AttributionTest(unittest.TestCase):
    def setUp(self):
        self.roster = {135: dict(idea="rev1", modes={"MAGN": "long"}, enabled=True, canExecute=True)}
        self.trade = {
            "strategyLink": dict(entryDecisionId="A", strategyID=135, revision="rev1"),
            "entryDecision": dict(id="A", ticker="MAGN", buy=True,
                                  strategyOrigin=dict(strategyRevisionID="rev1", strategyNumber=135)),
            "ticker": "MAGN", "qty": 10, "pnl": -1.2, "commission": 0.2, "commissionSource": "broker",
            "cashFlow": dict(Schema="observed-lifecycle-cash-v1", Ticker="MAGN", Short=False,
                             EntryShares=10, ExitShares=10, EntryNotionalRub=200,
                             ExitNotionalRub=199, FeesRub=0.2, SeedShares=0, UnconfirmedFees=False)
        }

    def test_identity_instead_of_display_name(self):
        self.assertEqual(compatible(self.trade, self.roster), (135, "MAGN"))
        for section, key, val in [("strategyLink", "revision", "rev2"), ("strategyLink", "strategyID", 12),
                                  ("entryDecision", "ticker", "VKCO"), ("entryDecision", "id", "B")]:
            candidate = deepcopy(self.trade)
            candidate[section][key] = val
            self.assertIsNone(compatible(candidate, self.roster))
        self.roster[135]["modes"] = {"VKCO": "long"}
        self.assertIsNone(compatible(self.trade, self.roster))

    def test_costs_are_subtracted_once(self):
        self.assertEqual(money(self.trade), (200, -1, .2, -1.2))
        self.trade.update(isShort=True, pnl=.8)
        self.trade["cashFlow"]["Short"] = True
        self.assertEqual(money(self.trade), (200, 1, .2, .8))
        self.assertIsNone(compatible(self.trade, self.roster))

    def test_incomplete_flows_do_not_count_as_zero_profit(self):
        for key, value in [("UnconfirmedFees", True), ("EntryShares", 15),
                           ("SeedShares", 5), ("ExitShares", 9), ("FeesRub", 0)]:
            candidate = deepcopy(self.trade)
            candidate["cashFlow"][key] = value
            with self.assertRaises(ValueError):
                money(candidate)


if __name__ == "__main__":
    unittest.main()
