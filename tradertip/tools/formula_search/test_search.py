import csv
import json
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

import search
import catalog
from ranking import summarize, combine, table
from worker import holding_variants, ordering, watchlist


def arm():
    return dict(Closed=15, Entries=15, NetRub="200", ClosedNetRub="200", ClosedGrossRub="300",
                ClosedExecutionCostRub="100", WithoutBestFiveRub="80", MaxDrawdownPct=".12",
                ClosedByStrategy={"1": {"WithoutBestFiveRub": "55"}}, Covered=30, FirstCoverageGap="",
                Checks=dict(evaluated=112, unavailable=0, errors=0))


def trials():
    return [dict(Runs=[dict(Period=p, Delay=d, Sessions=30, Formula=arm(), ReceiptSHA256="a"*64,
                            UnconditionalControl=dict(arm(), NetRub="99")) for d in (2, 5)]) for p in search.PERIODS]


class SearchTest(unittest.TestCase):
    def test_all_four_scenarios_required(self):
        data = trials()
        self.assertTrue(summarize(data)["candidate"])
        for period in range(2):
            for delay in range(2):
                data = trials()
                data[period]["Runs"][delay]["Formula"].update(ClosedNetRub="-1", ClosedGrossRub="99")
                self.assertFalse(summarize(data)["profitable"])
        with self.assertRaises(ValueError):
            summarize(data[:1])

    def test_rejects_open_or_concentrated_profit_gaps_and_no_control_advantage(self):
        for change in (dict(Entries=16), dict(WithoutBestFiveRub="-0.2"), dict(Covered=29),
                       dict(Closed=1, Entries=1), dict(NetRub="98"),
                       dict(Checks=dict(errors=0, unavailable=1, evaluated=50))):
            data = trials()
            data[0]["Runs"][1]["Formula"].update(change)
            self.assertFalse(summarize(data)["candidate"], change)

    def test_inconsistent_fees_are_not_ranked(self):
        data = trials()
        data[0]["Runs"][0]["Formula"]["ClosedGrossRub"] = "400"
        with self.assertRaises(ValueError):
            summarize(data)

    def test_combines_only_selected_tickers_and_one_revision(self):
        def item(t, v):
            return {"rule": dict(number=42, modes={t: "long"}, version=v)}
        a = item("SBER", "a")
        combined = combine({}, [a, item("OZON", "a")])
        self.assertEqual(combined["strategies"][0]["modes"], {"SBER":"long", "OZON":"long"})
        self.assertEqual(a["rule"]["modes"], {"SBER": "long"})
        with self.assertRaises(ValueError):
            combine({}, [a, item("OZON", "b")])
        self.assertEqual(watchlist({}, ["SBER"])["tickers"], ["LKOH", "SBER"])

    def test_every_plan_key_runs_once(self):
        for bases, variants in ((0,3), (1,1), (11,0), (4,10), (175,27)):
            cases = {i: {"rule": {"idea": "abc"} if i < bases else {}} for i in range(bases+variants)}
            self.assertEqual(sorted(ordering(cases)), sorted(cases))

    def test_resume_reuses_valid_result_and_retries_damage(self):
        with tempfile.TemporaryDirectory() as temp, patch.object(search, "simulate") as run, patch.object(search, "validate"):
            root = Path(temp)
            run.return_value = {"report": 1}
            for _ in range(2):
                self.assertEqual(search.replay(root, {"strategies":[]}, "early"), run.return_value)
            self.assertEqual(run.call_count, 1)
            file = next(root.glob("*.early.json"))
            changed = json.loads(file.read_bytes())
            changed["data"]["report"] = 99
            search.save(file, changed)
            self.assertEqual(search.replay(root, {"strategies":[]}, "early"), run.return_value)
            self.assertEqual(run.call_count, 2)
            search.replay(root, {"strategies":[]}, "late")
            self.assertEqual(run.call_count, 3)

    def test_live_or_unbound_receipt_refused(self):
        for record in (dict(ExecutionAuthorized=True), dict(ExecutionAuthorized=False, ValidatedOOS=True),
                       dict(ExecutionAuthorized=False, ValidatedOOS=False, Excluded=[], SelectionSHA256="wrong")):
            with self.assertRaises(ValueError):
                search.validate(record, {}, "early")

    def test_optimization_keeps_the_other_exit_clauses_and_never_chains(self):
        template = "position.net_return < -0.015 or position.age_seconds >= 14400"
        rule = dict(number=12, version="a", modes={"MAGN": "long"},
                    rules=dict(entryFormula="bars.open > 0", exitFormula=template))
        cases = {"x": {"rule": rule}}
        row = dict(key="x", profitable=True, kind="lab")
        children = list(holding_variants(cases, [row, dict(row, profitable=False), dict(row, kind="variant")]))
        self.assertEqual([c["rules"]["exitFormula"] for c in children],
                         [template.replace("14400", value) for value in ("7200", "28800")])
        self.assertEqual(rule["rules"]["exitFormula"], template)
        for expression in ("position.age_seconds >= 123.5", "position.age_seconds >= 100 * 60",
                           "position.age_seconds >= 1200 or position.age_seconds >= 1400"):
            rule["rules"]["exitFormula"] = expression
            self.assertEqual(list(holding_variants(cases, [row])), [])

    def test_joint_replay_keeps_longest_warmup_and_supplement(self):
        base = dict(rule=dict(number=9, version="a", modes={"GAZP":"long"}),
                    warmup=dict(extendedWarmup=52, warmupEngine="x"))
        other = dict(rule=dict(number=10, version="b", modes={"SNGS":"long"}),
                     warmup=dict(extendedWarmup=30, extraEngine="y", extraCoverage="z"))
        for rows in ([base, other], [other, base]):
            combined = combine({}, rows)
            self.assertEqual((combined["extendedWarmup"], combined["extraCoverage"]), (52, "z"))
        with self.assertRaises(ValueError):
            combine({}, [other, dict(other, warmup=dict(other["warmup"], extraCoverage="other"))])

    def test_missing_or_invalid_supplement_never_enters_plan(self):
        with tempfile.TemporaryDirectory() as temp:
            p = Path(temp)
            for period in ("early", "late"):
                search.save(p / (period+"-130.json"), dict(warmupDays=["a"], days=[period]))
            pins = dict.fromkeys(("a", "early", "late"), "a"*64)
            search.save(p/"extra.json", dict(Verified={"X":pins, "Y":dict(pins, early="bad"),
                        "Z":dict(pins), "Q":dict(early="a"*64)}, Missing={"Z":{"a":"daily"}}))
            with patch.object(catalog, "CAL", p), patch.object(catalog, "STATE", p):
                self.assertEqual(list(catalog.additional()), ["X"])

    def test_csv_includes_real_dates_and_denominators(self):
        data = trials()
        for period in data:
            for r in period["Runs"]:
                r.update(From="2026-03-31", Through="2026-05-31", Warmup=76)
        row = dict(summarize(data), ids=[12], ticker="PLZL", kind="lab")
        entry, = csv.DictReader(table([row]).splitlines(), delimiter=";")
        self.assertEqual((entry["Прогрев, сессий"],entry["Период 1 · С"],entry["Период 2 · Сессий"]),
                         ("76", "2026-03-31", "30"))


if __name__ == "__main__":
    unittest.main()
