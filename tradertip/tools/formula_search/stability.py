"""Measure portfolio interactions and concentration on fixed development data."""
import argparse
import csv
import io
import json
import os
from collections import defaultdict
from datetime import datetime, timezone, timedelta
from decimal import Decimal as D
from pathlib import Path

from compare import versions
from export import publish_csv
from ranking import summarize
from search import PERIODS, pack, pins, replay, save, sha, validate

MSK = timezone(timedelta(hours=3))


def pairs(selection):
    return [(r["number"], symbol) for r in selection["strategies"] for symbol in sorted(r["modes"])]


def remove(selection, excluded):
    # Leave even a now passive instrument on the original execution tape.
    keep = []
    for rule in selection["strategies"]:
        modes = {t: m for t, m in rule["modes"].items() if (rule["number"], t) not in excluded}
        if modes:
            keep.append(dict(rule, modes=modes))
    if not keep:
        raise ValueError("empty selection")
    return dict(selection, strategies=keep)


def label(pair):
    return "%d-%s" % pair


def bind(selection, binaries):
    actual = dict(selection)
    for k, key in (("extraEngine", "replay-extra"), ("warmupEngine", "replay-long")):
        if k in actual:
            actual[k] = binaries[key]
    return actual


def prepare(path, out, limit=32):
    data = json.loads(path.read_bytes())
    if (data["executionAuthorized"] is not False or data["validatedOOS"] is not False or
            data["dataKind"] != "PREVIOUSLY_VIEWED_HISTORY" or pins() != data["scope"]["inputs"]):
        raise ValueError("expected pinned offline study")
    source = data["portfolios"]["lab"]
    base = source["selection"]
    roster = pairs(base)
    if not 2 <= len(roster) <= limit or len(set(roster)) != len(roster):
        raise ValueError("holdout audit requires a small distinct roster")
    for period, raw in zip(PERIODS, source["receipts"]):
        validate(raw, base, period)
    if summarize(source["receipts"], joint=True)["metrics"] != source["metrics"]:
        raise ValueError("source figures differ")
    engines = out / "bin"
    binaries = versions(engines)
    base = bind(base, binaries)
    cases = {"reference": base, "reverse": dict(base,tickers=list(reversed(base["tickers"])))}
    cases.update({label(p): remove(base, {p}) for p in roster})
    plan = dict(source=sha(pack(data)), engines=binaries, inputs=data["scope"]["inputs"], cases=cases,
                rule="Drop a pair only if omitting it increases marked and closed profit at both delays in period one.",
                executionAuthorized=False, validatedOOS=False)
    folder = out/sha(pack(plan))
    save(folder/"plan.json", plan)
    print("plan", folder.name, flush=True)
    rows = {}
    for k, sel in cases.items():
        receipts = [replay(folder, sel, period, engines=engines) for period in PERIODS]
        if k == "reference":
            for prior, trace in zip(source["receipts"],receipts):
                runs = [{k:v for k,v in r.items() if k != "Fills"} for r in trace["Runs"]]
                if runs != prior["Runs"]:
                    raise ValueError("trace build changed the original receipt")
        rows[k] = receipts
        print(k,[r["Formula"]["NetRub"] for item in receipts for r in item["Runs"]],flush=True)
    return folder,plan,rows


def ledger(run, allowed, *, scenario='double-cost-delay'):
    """Reconstruct each flat-to-flat trade at executed prices, including split exits."""
    if scenario not in ("base", "double-cost-delay"):
        raise ValueError("unknown cost scenario")
    trades = []
    lot = None
    last = None
    for f in run["Fills"] or []:
        owner = int(f["strategyID"]), f["Ticker"]
        shares = f["Shares"]
        stamp = datetime.fromisoformat(f["KnownAt"]).astimezone(MSK)
        source = datetime.fromisoformat(f["SourceMinute"]).astimezone(MSK)
        price, fee = D(f["Price"]), D(f["CommissionRub"])
        if (owner not in allowed or f["Arm"] != "formula" or f["Scenario"] != scenario
                or type(shares) is not int or shares <= 0 or f["Lot"] <= 0 or shares % f["Lot"] != 0
                or f["Buy"] != f["Entry"] or price <= 0 or fee < 0
                or stamp != source + timedelta(minutes=1) or last is not None and stamp < last
                or source < datetime.fromisoformat(f["EligibleAt"]) or not run["From"] <= str(source.date()) <= run["Through"]):
            raise ValueError("unbound, non-causal or invalid execution")
        last = stamp
        if f["Entry"]:
            if lot is not None or D(f["RealizedNetRub"]) != 0:
                raise ValueError("overlapping position")
            debit = price * shares + fee
            lot = dict(number=owner[0], ticker=owner[1], shares=shares, entered=stamp.isoformat(),
                       entryPrice=str(price), debitRub=str(debit), partialExits=0)
            remaining, total, charged, marked = shares, D(0), fee, D(0)
            continue
        if lot is None or (lot["number"],lot["ticker"]) != owner or shares > remaining:
            raise ValueError("unmatched exit")
        remaining -= shares
        total += price * shares - fee
        charged += fee
        marked += D(f["RealizedNetRub"])
        if remaining:
            lot["partialExits"] += 1
            continue
        net = total - D(lot["debitRub"])
        if marked != net:
            raise ValueError("fill P/L differs from debits and credits")
        trades.append(dict(lot, closed=stamp.isoformat(), feesRub=str(charged),
                           creditRub=str(total), netRub=str(net)))
        lot = None
    f = run["Formula"]
    pnl = [D(t["netRub"]) for t in trades]
    closed = sum(pnl,D(0))
    if (len(pnl) != f["Closed"] or closed != D(f["ClosedNetRub"])
            or f["Entries"] != len(pnl) + int(lot is not None)):
        raise ValueError("closed trade reconciliation failed")
    gains = sorted((v for v in pnl if v > 0),reverse=True)
    losses = [v for v in pnl if v < 0]
    return dict(trades=trades, residual=lot, residualShares=remaining if lot else 0,
                closedRub=str(closed), winners=len(gains), losers=len(losses),
                withoutBestRub={str(i):str(closed-sum(gains[:i])) for i in (1,3,5)},
                winsRub=str(sum(gains,D(0))), lossesRub=str(sum(losses,D(0))),
                daysWithCloses=len({t["closed"][:10] for t in trades}))


def earlier_exclusions(early, roster):
    # Only the early, already-seen window may choose an omission. This is
    # conditional on the frozen shortlist, itself selected on both windows.
    def arm(raw):
        if [(r["Period"],r["Delay"]) for r in raw["Runs"]] != [("early",2),("early",5)]:
            raise ValueError("expected exactly two earlier scenarios")
        values = []
        for r in raw["Runs"]:
            f = r["Formula"]
            checks = f["Checks"]
            if (f["Covered"] != r["Sessions"] or f["FirstCoverageGap"] or not checks["evaluated"]
                    or checks["unavailable"] or checks["errors"]):
                raise ValueError("incomplete selection evidence")
            values.extend([D(f["ClosedNetRub"]),D(f["NetRub"])])
        return values
    ref = arm(early["reference"])
    return [p for p in roster if all(a>b for a,b in zip(arm(early[label(p)]),ref))]


def calculate(path, out):
    folder, plan, rows = prepare(path, out)
    base = plan["cases"]["reference"]
    exclude = earlier_exclusions({k:v[0] for k,v in rows.items()}, pairs(base))
    if exclude and len(exclude)<len(pairs(base)):
        chosen = remove(base, set(exclude))
        save(folder/"earlier-selection.json", chosen)
        rows["earlier"] = [replay(folder, chosen, p, engines=out/"bin") for p in PERIODS]
    else:
        chosen = None
    if versions(out/"bin") != plan["engines"] or pins() != plan["inputs"]:
        raise ValueError("inputs changed during audit")
    book, results = {}, {}
    for k, pair in rows.items():
        sel = chosen if k == "earlier" else plan["cases"][k]
        results[k] = summarize(pair,joint=True)
        if "coverage" in results[k]["flags"]:
            raise ValueError("incomplete stress comparison")
        book[k] = {r["Period"]+str(r["Delay"]):ledger(r, set(pairs(sel))) for p in pair for r in p["Runs"]}
    totals = {k:dict(row, selection=sha(pack(chosen if k=="earlier" else plan["cases"][k])),
                     trades={tag:{name:v for name,v in data.items() if name!="trades"} for tag,data in book[k].items()})
              for k,row in results.items()}
    report = dict(plan=folder.name, source=plan["source"], executionAuthorized=False, validatedOOS=False,
                  dataKind="PREVIOUSLY_VIEWED_HISTORY", earlierExclusions=exclude,
                  permutationIdentical=book["reference"]==book["reverse"], results=totals)
    save(folder/"audit.json", report)
    save(folder/"trades.json", book)
    output = io.StringIO()
    writer = csv.writer(output,delimiter=";")
    writer.writerow(["Состав","Период","Задержка, мин","Закрыто","В плюс","В минус","Чистый итог закрытий, ₽",
                     "С оценкой остатка, ₽","Без 5 лучших дней, ₽","Закрытия без лучшей сделки, ₽",
                     "Без 3 лучших сделок, ₽","Без 5 лучших сделок, ₽","Вклад исключённой пары, ₽","Хеш квитанции"])
    for name,row in totals.items():
        for k,f in row["metrics"].items():
            b = row["trades"][k]
            caption = {"reference":"Все пары","reverse":"Обратный порядок бумаг","earlier":"Отбор по первому периоду"}
            delta = "" if name in caption else str(D(totals["reference"]["metrics"][k]["NetRub"])-D(f["NetRub"]))
            nums = [f["ClosedNetRub"], f["NetRub"], f["WithoutBestFiveRub"], *[b["withoutBestRub"][i] for i in ("1","3","5")], delta]
            writer.writerow([caption.get(name,"Без "+name), f["From"]+" — "+f["Through"], k[-1],
                             f["Closed"], b["winners"], b["losers"], *[v.replace(".",",") for v in nums], f["receipt"]])
    publish_csv(folder/"stability.csv",output.getvalue())
    for name, row in totals.items():
        print(name,[round(float(r["NetRub"]),2) for r in row["metrics"].values()],
              [round(float(t["withoutBestRub"]["5"]),2) for t in row["trades"].values()])
    print("identical",report["permutationIdentical"],"omitted",exclude)
    return folder


if __name__=="__main__":
    cli=argparse.ArgumentParser()
    cli.add_argument("comparison",type=Path)
    cli.add_argument("out",type=Path)
    args=cli.parse_args()
    os.umask(0o077)
    calculate(args.comparison,args.out.resolve())
