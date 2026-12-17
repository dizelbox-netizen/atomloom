import json
import tempfile
import unittest
from decimal import Decimal as D
from pathlib import Path
from unittest.mock import patch

from catalog import valued_result
from service import review_status
from search import save, pack, sha
from risk_review import priority, review
from snapshot import budget_sensitive
from stability import earlier_exclusions, ledger, remove
from transfer import formulas


def fill(qty, minute, buy, price, fee, profit):
    return dict(strategyID="42",Ticker="SBER",Shares=qty,Arm="formula",Scenario="double-cost-delay",
                KnownAt=f"2026-01-01T12:{minute+1:02d}:00+03:00",SourceMinute=f"2026-01-01T12:{minute:02d}:00+03:00",
                EligibleAt="2026-01-01T12:00:00+03:00",Lot=1,Buy=buy,Entry=buy,Price=str(price),
                CommissionRub=str(fee),RealizedNetRub=str(profit))


def example():
    return dict(From="2026-01-01",Through="2026-01-02", Formula=dict(Closed=1,Entries=1,ClosedNetRub="5.1"),
                Fills=[fill(3,1,True,10,"0.3",0),fill(1,2,False,11,"0.2","0.7"),
                       fill(2,3,False,"12.5","0.4","4.4")])


def scenario(val, delay, refused=0):
    return dict(Period="early", Delay=delay, Sessions=10, Formula=dict(
        Covered=10, FirstCoverageGap="", NetRub=str(val), ClosedNetRub=str(val),
        Checks=dict(evaluated=12, errors=0, unavailable=0)),
        EntryBudgetCounts={"double-cost-delay":{"formula":{"LossRefusals":refused}}})


class StabilityTest(unittest.TestCase):
    def test_laboratory_period_total_and_valuation(self):
        sample = dict(completeSessions=76, markedSessions=95, observedNetRub="95651.8196",
                      withMarksNetRub="95616.5216")
        self.assertEqual(valued_result(sample, 171), (D("95616.5216"), True))
        self.assertIsNone(valued_result(sample, 172))
        self.assertEqual(valued_result(dict(sample, withMarksNetRub="-25"), 171), (D("-25"), True))
        self.assertIsNone(valued_result(dict(sample, withMarksNetRub=None), 171))
        self.assertEqual(valued_result(dict(sample, annualSimplePct="0"), 171), (D("95651.8196"), False))
        with self.assertRaises(ValueError):
            valued_result(dict(sample, withMarksNetRub="NaN"), 171)

    def test_review_status_separates_current_progress_and_frozen_publication(self):
        with tempfile.TemporaryDirectory() as tmp:
            home = Path(tmp)
            scope = "a" * 64
            sel = {"strategies": [1]}
            snap = dict(selection=sel, sha256=sha(pack(sel)), release="r1")
            result = dict(scope=dict(roster=snap["sha256"], release="r1"), review=dict(done=98))
            save(home/"roster.json",snap)
            save(home/scope/"comparison.json",result)
            save(home/"latest.json",dict(scope=scope,sha256=sha(pack(result)),captured="a",updated="b"))
            self.assertTrue(review_status(home)["currentSnapshotMatches"])
            save(home/"review-status.json",dict(done=106))
            save(home/"roster.json",dict(snap, release="r2"))
            status = review_status(home)
            self.assertFalse(status["currentSnapshotMatches"])
            self.assertEqual(status["progress"]["done"],106)
            self.assertEqual(status["lastPublished"]["done"],98)
            save(home/scope/"comparison.json",dict(result,review=dict(done=0)))
            with self.assertRaisesRegex(ValueError,"comparison changed"):
                review_status(home)

    def test_partial_exits_one_trade_and_residual(self):
        row=example()
        book=ledger(row,{(42,"SBER")})
        self.assertEqual(len(book["trades"]),1)
        self.assertEqual(book["trades"][0]["partialExits"],1)
        self.assertEqual(D(book["closedRub"]),D("5.1"))
        self.assertEqual(D(book["withoutBestRub"]["5"]),D(0))
        row["Fills"].pop()
        row["Formula"].update(Closed=0,ClosedNetRub="0")
        book=ledger(row,{(42,"SBER")})
        self.assertEqual((book["residualShares"],book["trades"]),(2,[]))

    def test_wrong_owner_missing_fee_out_of_order_or_oversell_rejected(self):
        for fields in (dict(Ticker="YDEX"),dict(strategyID="2"),dict(CommissionRub=0),
                       dict(KnownAt="2026-01-01T12:00:00+03:00"),dict(Shares=4),
                       dict(RealizedNetRub=999),dict(Arm="unconditional")):
            row=example()
            row["Fills"][-1].update(fields)
            with self.assertRaises(ValueError):
                ledger(row,{(42,"SBER"),(42,"YDEX")})

    def test_excluding_a_pair_keeps_its_other_symbols_and_tape(self):
        sel=dict(strategies=[dict(number=1,modes={"A":"long","B":"long"}),dict(number=2,modes={"A":"long"})],
                 tickers=["B","A","C"])
        reduced=remove(sel,{(1,"A")})
        self.assertEqual(reduced["tickers"],sel["tickers"])
        self.assertEqual(reduced["strategies"][0]["modes"],{"B":"long"})
        self.assertIn("A",sel["strategies"][0]["modes"])

    def test_exclusion_requires_two_strict_improvements_without_future_data(self):
        cases={"reference":dict(Runs=[scenario(2,d) for d in (2,5)]),
               "1-A":dict(Runs=[scenario(3,d) for d in (2,5)])}
        self.assertEqual(earlier_exclusions(cases,[(1,"A")]),[(1,"A")])
        cases["1-A"]["Runs"][0]["Formula"]["NetRub"]="2"
        self.assertEqual(earlier_exclusions(cases,[(1,"A")]),[])
        cases["1-A"]["Runs"][0]["Period"]="late"
        with self.assertRaises(ValueError):
            earlier_exclusions(cases,[(1,"A")])

    def test_budget_sensitivity_only_orders_work(self):
        trials=[dict(Runs=[scenario(-2,2,1),scenario(3,5)])]
        self.assertTrue(budget_sensitive(trials))
        trials[0]["Runs"][1]["Formula"]["NetRub"]="0"
        self.assertFalse(budget_sensitive(trials))
        cases={k:dict(rule=dict(idea="lab")) for k in ("no","hit","retry","win","other")}
        prior=[dict(key="win",profitable=True,budgetSensitive=True),
               dict(key="no",profitable=False,budgetSensitive=False),
               dict(key="hit",profitable=False,budgetSensitive=True)]
        result=priority(cases,prior,{"retry":{},"obsolete":{}})
        self.assertEqual(result,["win","retry","hit","no","other"])

    def test_failure_of_one_pair_preserves_others_and_its_prior_period(self):
        cases={k:dict(rule=dict(idea="lab",number=i,modes={k:"long"}),ids=[i]) for i,k in enumerate(["A","B","C"],1)}
        def replay(folder,sel,p,engines):
            if sel["strategies"][0]["number"]==2 and p=="late":
                raise RuntimeError("timeout")
            return p
        with tempfile.TemporaryDirectory() as tmp, patch("risk_review.replay",side_effect=replay), \
                patch("risk_review.summarize",return_value=dict(profitable=False,candidate=False,flags=["loss"],worstClosedRub="-2")), \
                patch("risk_review.table",return_value="csv"):
            folder=Path(tmp)/'sample'
            done,status=review(folder,dict(trading=dict(maxDailyLoss=.05)),cases,[],{},folder,"x",3,1)
            self.assertEqual([r["key"] for r in done],["A","C"])
            self.assertEqual((status["errors"],status["pending"],status["state"]),(1,0,"incomplete"))
            self.assertEqual(list(json.loads((folder/"retry.json").read_bytes())),["B"])

    def test_transfer_freezes_ticker_set_and_exit_window(self):
        root=dict(number=1198,version="p",modes={"VTBR":"long"},
                  rules=dict(universeFormula='bars(60,"VTBR")',entryFormula="sma(bars.close,89) > 0",
                             exitFormula="bars.close > sma(bars.close,89)"))
        rows=list(formulas(root,["SBER","VTBR"]))
        self.assertEqual(len(rows),3)
        for rule,n in zip(rows,[89,60,120]):
            self.assertEqual(list(rule["modes"]),["SBER","VTBR"])
            self.assertIn(","+str(n)+")",rule["rules"]["exitFormula"])
            self.assertIn(","+str(n)+")",rule["rules"]["entryFormula"])
