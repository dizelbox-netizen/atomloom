import copy
import unittest
from protocol_study import bind, violations


class ContractTest(unittest.TestCase):
    def setUp(self):
        self.selection = dict(strategies=[dict(number=1, version="v", modes=dict(A="long",B="long"))])
        self.policies = {(1,t):dict(version="v", number=1, ticker=t, entryFrom=start, entryUntil=860, maxEntries=1)
                         for t,start in (("A",615),("B",630))}

    def test_sessions_are_explicit_and_do_not_mutate_the_baseline(self):
        original = copy.deepcopy(self.selection)
        self.assertIs(bind(self.selection,self.policies,"baseline"), self.selection)
        for mode in ["both","clock","count","session"]:
            trial=bind(self.selection,self.policies,mode)
            w=trial["strategies"][0]["entryWindows"]
            self.assertEqual(w["B"]["From"],605 if mode=="count" else 630)
            self.assertEqual(w["A"]["Until"],1112 if mode=="count" else 860)
            self.assertEqual(w["A"]["MaxEntries"],0 if mode=="clock" else 1)
            self.assertEqual(bool(trial.get("studyShortSession")),mode=="session")
        self.assertEqual(self.selection,original)

    def test_missing_or_stale_rule_never_inherits_another_window(self):
        for changes in ({"version":"old"},{"number":2},{"ticker":"B"}):
            with self.subTest(changes=changes), self.assertRaises(ValueError):
                bind(self.selection,{k:dict(row,**changes)if k[1]=="A"else row for k,row in self.policies.items()},"both")
        del self.policies[1,"A"]
        with self.assertRaises(ValueError):
            bind(self.selection,self.policies,"clock")

    def test_decision_clock_day_and_repeat_count_are_per_pair(self):
        def fill(ticker, at, entry=True):
            return dict(Ticker=ticker,strategyID="1",EligibleAt=at,Entry=entry)
        run=dict(Delay=5, Fills=[
            fill("A","2026-12-14T07:20:00Z"),
            fill("A","2026-12-14T07:26:00Z",False),
            fill("B","2026-12-14T11:25:00Z"),
            fill("A","2026-12-14T11:26:00Z"),
            fill("A","2026-12-15T07:20:00Z"),
            fill("X","2026-12-15T07:20:00Z")])
        w=bind(self.selection,self.policies,"both")["strategies"][0]["entryWindows"]
        self.assertEqual(violations(run,{(1,t):v for t,v in w.items()}),
                         dict(repeat=1,outside=1,either=1,unknown=1))
