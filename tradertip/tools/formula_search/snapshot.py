"""Snapshot completed stress tests, then check positive sets on one model account."""
import argparse
import json
from collections import Counter
from decimal import Decimal
from pathlib import Path

from export import export_catalog, publish_csv
from primary import Study
from ranking import combine, summarize, table
from search import STATE, PERIODS, pack, pins, replay, save, sha
from worker import rank_key, watchlist


def budget_sensitive(receipts):
    # A previously losing scenario without any daily stop refusal could
    # not be fixed by increasing that stop alone. This only changes order.
    for data in receipts:
        for run in data["Runs"]:
            arm = run["Formula"]
            refusals = run["EntryBudgetCounts"]["double-cost-delay"]["formula"]["LossRefusals"]
            if not refusals and (arm["NetRub"] is None or arm["Checks"]["errors"] or arm["Checks"]["unavailable"]
                                 or min(Decimal(arm["NetRub"]), Decimal(arm["ClosedNetRub"])) <= 0):
                return False
    return True


def verified_results():
    state = json.loads((STATE/"background.json").read_bytes())
    folder = STATE/state["scope"]
    catalog = json.loads((STATE/"catalog.json").read_bytes())
    plan = json.loads((folder/(state["plan"]+".plan.json")).read_bytes())
    if (sha(pack(plan)) != state["plan"] or sha(pack(plan["scope"])) != state["scope"]
            or pins() != plan["scope"]["inputs"] or sha(pack(catalog)) != plan["catalog"]):
        raise ValueError("catalog or study has changed, retry after the next refresh")
    account = plan["scope"]["account"]
    cases = plan["cases"]
    study = Study(plan["scope"], STATE)
    rows = []
    for key, case in cases.items():
        rule = case["rule"]
        selection = dict(watchlist(account, rule["modes"]), strategies=[rule], **case.get("warmup", {}))
        cached = study.read(selection)
        if cached is None:
            continue
        origin, data = cached
        kind = "lab" if "idea" in rule else "variant" if "parent" in rule else "new"
        rows.append(dict(key=key, ticker=next(iter(rule["modes"])), kind=kind, parent=rule.get("parent"),
                         ids=case["ids"], receiptScope=origin, budgetSensitive=budget_sensitive(data), **summarize(data)))
    # A reader may see newly completed receipts between publications. It must
    # never silently lose receipts that the writer already reported as done.
    if len(rows) < state["done"]:
        raise ValueError("previously published primary receipts are missing or invalid")
    study.check_versions()
    rows.sort(key=rank_key)
    return state, folder, catalog, plan, rows


def snapshot(out):
    state, folder, catalog, plan, rows = verified_results()
    account = plan["scope"]["account"]
    cases = plan["cases"]
    study = Study(plan["scope"], STATE)
    results = dict(state=state, verified=len(rows), executionAuthorized=False, validatedOOS=False,
                   positive=[r for r in rows if r["profitable"]], candidates=sum(r["candidate"] for r in rows),
                   issues=dict(Counter(flag for r in rows for flag in r["flags"])), portfolios={})
    for kind in ("lab", "all"):
        selected = [cases[r["key"]] for r in results["positive"] if kind == "all" or r["kind"] == kind]
        if not selected:
            continue
        selection = combine(account, selected)
        selection = watchlist(selection, [symbol for case in selected for symbol in case["rule"]["modes"]])
        selection = study.actual(selection)
        data = [replay(folder, selection, p, engines=study.engines) for p in PERIODS]
        study.check_versions()
        results["portfolios"][kind] = dict(selection=selection, receipts=data, **summarize(data, joint=True))
    if pins() != plan["scope"]["inputs"]:
        raise ValueError("inputs changed during replay")
    out.mkdir(exist_ok=True, parents=True)
    save(out/"expanded.json", results)
    publish_csv(out/"expanded-snapshot.csv", table(rows))
    publish_csv(out/"catalog.csv", export_catalog(catalog))
    print(len(rows), len(cases), len(results["positive"]), results["candidates"])
    for kind, row in results["portfolios"].items():
        print(kind, row["flags"], [(k, t["Closed"], t["NetRub"], t["WithoutBestFiveRub"]) for k,t in row["metrics"].items()])


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("out", type=Path)
    snapshot(parser.parse_args().out)
