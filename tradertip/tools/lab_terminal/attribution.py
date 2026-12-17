"""Reconcile Sandbox cash flows with the exact active strategy revisions. GET only."""
import argparse
import csv
from datetime import datetime
import json
from math import fsum, isclose, isfinite
from pathlib import Path
from urllib.request import build_opener, HTTPRedirectHandler, ProxyHandler
from zoneinfo import ZoneInfo

ROOT = Path(__file__).resolve().parents[2]
REF = ROOT / "docs/ui-audit/evidence/turnover-selection-2026-12-16"
MSK = ZoneInfo("Europe/Moscow")


class Local(HTTPRedirectHandler):
    def redirect_request(self, *args):
        raise ValueError("Unexpected redirect")


def get(resource):
    with build_opener(ProxyHandler({}), Local()).open(
        "http://127.0.0.1:18080/api/" + resource, timeout=15
    ) as response:
        return json.load(response)


def compatible(trade, roster):
    link, decision = trade.get("strategyLink") or {}, trade.get("entryDecision") or {}
    origin = decision.get("strategyOrigin") or {}
    sid = link.get("strategyID")
    ref = roster.get(sid)
    if (not ref or not decision.get("id") or decision["id"] != link.get("entryDecisionId")
            or decision.get("ticker") != trade.get("ticker") or trade.get("entryDecisionIssue")
            or not decision.get("buy") or trade.get("isShort")
            or not ref.get("canExecute") or not ref.get("enabled")
            or ref["modes"].get(trade["ticker"]) not in ("long", "long_short")
            or origin.get("strategyNumber") != sid
            or link.get("revision") != ref["idea"] or origin.get("strategyRevisionID") != ref["idea"]):
        return None
    return sid, trade["ticker"]


def money(trade):
    flow = trade["cashFlow"]
    if (flow["Schema"] != "observed-lifecycle-cash-v1" or flow["Ticker"] != trade["ticker"]
            or flow["UnconfirmedFees"] or flow["SeedShares"] or flow["EntryShares"] != flow["ExitShares"]
            or flow["EntryShares"] != trade["qty"] or flow["Short"] != bool(trade.get("isShort"))
            or trade["commissionSource"] != "broker"):
        raise ValueError("Cash flow requires manual verification")
    buy, sale, fees = (flow[k] for k in ("EntryNotionalRub", "ExitNotionalRub", "FeesRub"))
    gross = (sale - buy) * (-1 if flow["Short"] else 1)
    if (not all(map(isfinite, (buy, sale, fees))) or not buy > 0 or fees < 0
            or not isclose(gross - fees, trade["pnl"], rel_tol=0, abs_tol=.005)
            or not isclose(fees, trade["commission"], rel_tol=0, abs_tol=.005)):
        raise ValueError("Broker cash flows differ from reported result")
    return buy, gross, fees, gross - fees


def reconcile(out):
    if get("execution/status")["environment"] != "SANDBOX":
        raise ValueError("Sandbox required")
    roster = {r["strategyID"]: r for r in get("research/strategy-ideas?action=enabled")["strategies"]}
    active = {(n, t): [] for n, r in roster.items() for t in r["modes"]}
    journal = get("analytics?group=strategy")
    if get("execution/status")["environment"] != "SANDBOX":
        raise ValueError("Mode changed")
    report = {"asOf": datetime.now(MSK).isoformat(), "active": [], "qa": [], "other": []}
    seen = set()
    for trade in journal["trades"]:
        flow = trade["cashFlow"]["Digest"]
        if not flow or flow in seen:
            raise ValueError("Missing or duplicate cash flow")
        seen.add(flow)
        cash = money(trade)
        if (trade.get("strategy") or "").startswith("Sandbox QA "):
            report["qa"].append(cash)
        elif (key := compatible(trade, roster)):
            active[key].append(cash)
            report["active"].append(cash)
        else:
            report["other"].append(cash)
    if len(seen) != journal["summary"]["count"] or not isclose(
            fsum(row[3] for name in ("active", "qa", "other") for row in report[name]),
            journal["summary"]["total"], rel_tol=0, abs_tol=.005):
        raise ValueError("Journal count or net mismatch")
    for k in ("active", "qa", "other"):
        rows = report[k]
        report[k] = dict(closed=len(rows), fees=round(fsum(x[2] for x in rows), 6),
                         net=round(fsum(x[3] for x in rows), 6))
    reference = json.loads((REF / "roster.selection.json").read_text())["strategies"]
    original = {r["number"]: r for r in reference}
    with (REF / "registered.csv").open(encoding="utf-8-sig") as file:
        lab = {(r["pair"], r["version"], r["cost"]):r for r in csv.DictReader(file, delimiter=";")
               if r["limit"] == "pct5"}
    out.mkdir(parents=True, exist_ok=True)
    with (out / "active-pairs.csv").open("w", encoding="utf-8-sig", newline="") as file:
        writer = csv.writer(file, delimiter=";")
        writer.writerow(["Стратегия", "Акция", "Режим", "Закрыто лонгов", "До комиссий, ₽", "Комиссии, ₽",
                         "Чистыми, ₽", "На покупки, %", "Тест с", "Тест по", "Лимит 5% · счёт, ₽",
                         "Лимит 5% · двойные расходы и задержка · счёт, ₽", "Версия"])
        fmt = lambda x: str(round(x, 6)).replace(".", ",")
        for (sid, ticker), closes in sorted(active.items(), key=lambda row: (-len(row[1]),row[0])):
            ref, saved = roster[sid], original.get(sid, {})
            buy, gross, fees, net = (fsum(x[j] for x in closes) for j in range(4))
            values = [fmt(x) for x in (gross, fees, net, net / buy * 100)] if closes else [""]*4
            tests = [""] * 4
            if (ref["idea"] == saved.get("idea") and saved.get("version")==ref["version"]
                    and saved["modes"].get(ticker) == ref["modes"][ticker]):
                rows = [lab.get((f"{sid}-{ticker}", ref["version"], c)) for c in ("base", "double-cost-delay")]
                if all(rows) and rows[0]["start"]==rows[1]["start"] and rows[0]["end"]==rows[1]["end"]:
                    tests = [rows[0]["start"],rows[0]["end"],*[fmt(float(x["accountNet"])) for x in rows]]
            writer.writerow([sid,ticker,ref["modes"][ticker],len(closes),*values,*tests,ref["version"]])
    report.update(assignments=len(active), withClosures=sum(bool(v) for v in active.values()))
    (out / "cash-check.json").write_text(json.dumps(report, indent=2)+"\n")
    print(report)


if __name__ == "__main__":
    cli = argparse.ArgumentParser(description=__doc__)
    cli.add_argument("out",type=Path)
    reconcile(cli.parse_args().out)

