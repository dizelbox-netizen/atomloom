"""Match Sandbox closes to pre-existing trials. All requests are local GETs."""
import argparse
from collections import Counter, defaultdict
from contextlib import closing
import csv
from datetime import datetime
from decimal import Decimal as D
import json
from pathlib import Path
import sys
from urllib.parse import quote

if not __package__:
    sys.path.insert(0, str(Path(__file__).resolve().parents[3]))

from tools.formula_search.entry_scope import ensure
from tools.lab_queue.compact_receipts.screen import PROFIT, REGISTRY, arm, readonly, sha
from tools.lab_terminal.attribution import MSK, compatible, get, money
from tools.lab_terminal.decision_audit.history import (
    MODES, REVIEW, frozen, historical_summary, load_history,
)

UNIT = D("0.0000001")
FORWARD = datetime(2026, 12, 21, tzinfo=MSK)


def at(value):
    dt = datetime.fromisoformat(value)
    ensure(dt.tzinfo is not None, "Time zone required")
    return dt.astimezone(MSK)


def source():
    status = get("execution/status")
    ensure(status["environment"] == "SANDBOX" and status["readOnly"] and status["engineAvailable"],
           "Read-only Sandbox required")
    return status["sourceSHA256"]


def cash(trade):
    money(trade)
    flow = trade["cashFlow"]
    buy, sell, fees = [D(str(flow[k])).quantize(UNIT)
                       for k in ("EntryNotionalRub", "ExitNotionalRub", "FeesRub")]
    gross = (sell - buy) * (-1 if flow["Short"] else 1)
    return dict(gross=gross, fees=fees, net=gross - fees)


def check_journal(trades, report):
    for field in (lambda t: t["id"], lambda t: t["cashFlow"]["Digest"]):
        keys = [field(t) for t in trades]
        ensure(all(keys) and len(set(keys)) == len(keys), "Duplicate or missing trade or cash flow")
    by_id = lambda rows: sorted(rows, key=lambda t: t["id"])
    summary = report["summary"]
    ensure(by_id(trades) == by_id(report["trades"]) and len(trades) == summary["count"],
           "Snapshot changed, rerun")
    net = sum(cash(t)["net"] for t in trades)
    ensure(abs(net - D(str(summary["total"]))) < D(".005"), "Cash mismatch")


def latest(study, key, pin, decision):
    n, ticker = key
    ensure((study["strategyID"], study["strategyRevisionID"], study["strategyVersionSHA256"])
           == (n, pin["idea"], pin["version"]), "Strategy identity")
    options = {}
    for attempt in study["minuteAttempts"]:
        if attempt["ticker"] != ticker or attempt["direction"] != "long":
            continue
        stamp = at(attempt["recordedAt"])
        if stamp < decision:
            ensure(stamp not in options, "Ambiguous trial timestamps")
            options[stamp] = attempt
    ensure(options, "Missing pre-decision trial")
    trial = options[max(options)]
    ensure(trial["trialID"] == pin["trial"] and trial["receiptSHA256"] == pin["pin"]
           and trial["fromDay"] == pin["start"] and trial["throughDay"] == pin["end"]
           and pin["end"] < decision.date().isoformat(), "Different or overlapping trial")
    return trial


def verify_trial(db, trial, pin):
    rows = db.execute("""
        SELECT f.receipt, s.document, s.sha256, t.recorded_at
        FROM factory_minute_screen f
        JOIN trial t ON t.id=f.trial AND t.result_sha256=f.sha256
        JOIN specification s ON s.id=t.specification
        WHERE f.trial=? AND f.ticker=? AND f.version=? AND f.idea=? AND f.sha256=?""",
        (pin["trial"], pin["symbol"], pin["version"], pin["idea"], pin["pin"])).fetchall()
    ensure(len(rows) == 1, "Missing or duplicate trial")
    raw, doc, digest, recorded = rows[0]
    ensure(sha(raw) == pin["pin"] and sha(doc) == digest and at(recorded) == at(trial["recordedAt"]),
           "Trial digest or date")
    receipt, spec = json.loads(raw, parse_float=D), json.loads(doc, parse_float=D)
    for record in (receipt, spec):
        ensure(record["ideaID"] == pin["idea"] and record["ticker"] == pin["symbol"]
               and record["strategyVersionSHA256"] == pin["version"]
               and record["executionAuthorized"] is False and record["validatedOOS"] is False, "Trial identity")
    ensure(receipt["trialID"] == pin["trial"] and receipt["protocolSHA256"] == digest, "Protocol")
    days = spec["policy"]["days"]
    ensure(days == [d["day"] for d in receipt["days"]] == sorted(set(days))
           and days[0] == pin["start"] and days[-1] == pin["end"] and len(days) == pin["days"], "Trial dates")
    p = spec["policy"]["execution"]
    ensure(not p.get("allowShort") and not p.get("AllowShort") and p["MaxEntries"] == 1
           and p["SessionFrom"] == 600 and p["SessionUntil"] == 868 and p["carryPositions"]
           and p["CapitalRub"] == p["OrderRub"] == trial["capitalRub"] == trial["orderRub"] == 1000000
           and p["CommissionBP"] == 5, "Original policy")
    for k in ("EntryFrom", "EntryUntil", "SessionFrom", "SessionUntil"):
        ensure(trial["window"][k[0].lower() + k[1:]] == p[k], "Trading hours")
    for c, name in zip(PROFIT, ("base", "stress"), strict=True):
        result = arm(receipt, c)
        ensure(result and all(result[k] == D(pin[name][k]) for k in ("net", "first", "second", "closed", "open")),
               "Trial scores")
    return p["EntryFrom"], p["EntryUntil"]


def scope(decision, start, end):
    ensure(0 <= start <= end < 1440, "Invalid window")
    minute = decision.hour * 60 + decision.minute
    return "early" if minute < start else "late" if minute > end else "inside"


def exit_kind(reason):
    for prefix, name in [("панический стоп", "stop"), ("Проактивная фиксация", "profitLock"),
                         ("выход по формуле Лаборатории", "formula")]:
        if reason.startswith(prefix):
            return name
    return "other"


def summarize(rows):
    return dict(closed=len(rows), wins=sum(r["net"] > 0 for r in rows),
                gross=sum((r["gross"] for r in rows), D(0)), fees=sum((r["fees"] for r in rows), D(0)),
                net=sum((r["net"] for r in rows), D(0)),
                losses=sum((-r["net"] for r in rows if r["net"] < 0), D(0)),
                feeOnly=sum(r["gross"] == 0 and r["net"] < 0 for r in rows),
                feeReversed=sum(r["gross"] > 0 > r["net"] for r in rows))


def groups(rows):
    result = {"all": summarize(rows)}
    for field in ("period", "scope", "entry", "exitKind", "selected", "ticker", "aligned"):
        buckets = defaultdict(list)
        for row in rows:
            buckets[str(row[field])].append(row)
        result[field] = {k: summarize(v) for k, v in buckets.items()}
    return result


def verify_previous(rows, snapshot):
    cutoff = at(snapshot["checked"])
    old = [r for r in rows if at(r["sell"]) <= cutoff]
    ensure(len(old) == len(snapshot["rows"]), "Prior count changed")
    for current, saved in zip(old, snapshot["rows"], strict=True):
        ensure(all(current[k] == (D(v) if k == "net" else v) for k, v in saved.items()), "Prior evidence changed")


def forward_sample(rows, checked):
    # Use the decision date. A later exit alone does not qualify an old position.
    cohort = [r for r in rows if at(r["decision"]) >= FORWARD]
    return dict(start=FORWARD.isoformat(), started=checked >= FORWARD, results=groups(cohort) if cohort else None)


def closures(trades, refs, trials, chosen, scores):
    previous = json.loads(frozen(REVIEW / "live.json"))
    cutoff = at(previous["checked"])
    studies, matched, categories = {}, {}, defaultdict(list)
    pending = []
    for trade in sorted(trades, key=lambda t: at(t["entryTime"])):
        key = compatible(trade, refs)
        if (trade.get("strategy") or "").startswith("Sandbox QA "):
            categories["qa"].append(cash(trade))
            continue
        if not key:
            categories["other"].append(cash(trade))
            continue
        n, ticker = key
        ensure(key in scores and refs[n]["idea"] == trials[key]["idea"], "Unmatched active strategy")
        decision, buy, sell = map(at, (trade["entryDecision"]["at"], trade["entryTime"], trade["exitTime"]))
        ensure(decision <= buy <= sell and (buy - decision).total_seconds() < 120, "Trade clock")
        if n not in studies:
            studies[n] = get("research/strategy-ideas?action=instruments&idea=" + quote(refs[n]["idea"], safe=""))
        trial = latest(studies[n], key, trials[key], decision)
        ensure(matched.setdefault(key, trial) == trial, "Trial changed")
        pending.append((decision, key, buy, sell, trade))

    # No network I/O while the SQLite snapshot holds WAL pages.
    with closing(readonly(REGISTRY)) as db:
        db.execute("PRAGMA query_only=ON")
        db.execute("BEGIN")
        windows = {k: verify_trial(db, v, trials[k]) for k, v in matched.items()}

    ordinal, rows = Counter(), []
    for decision, key, buy, sell, trade in sorted(pending, key=lambda x: x[0]):
        start, end = windows[key]
        timing = scope(decision, start, end)
        ordinal[key, decision.date()] += 1
        index = ordinal[key, decision.date()]
        rows.append(dict(number=key[0], ticker=key[1], decision=decision.isoformat(), buy=buy.isoformat(),
                         sell=sell.isoformat(), entryFrom=start, entryUntil=end, scope=timing, numberInDay=index,
                         entry="first" if index == 1 else "repeat", aligned=timing == "inside" and index == 1,
                         selected=key in chosen, exitKind=exit_kind(trade["reason"]), **cash(trade),
                         period="prior" if sell <= cutoff else "new", through=trials[key]["end"],
                         recorded=at(matched[key]["recordedAt"]).isoformat(), receipt=trials[key]["pin"],
                         version=trials[key]["version"]))
    verify_previous(rows, previous)
    categories["active"] = rows
    return rows, {k: summarize(v) for k, v in categories.items()}


def capture():
    version = source()
    roster, trials, scores, chosen = load_history()
    resource = "research/strategy-ideas?action=enabled"
    enabled = get(resource)["strategies"]
    refs = {r["strategyID"]: r for r in enabled}
    ensure(len(refs) == len(enabled) and roster == {(n, t): (r["version"], m)
           for n, r in refs.items() for t, m in r["modes"].items()}, "Different assignments")
    trades = get("analytics/trades")
    rows, categories = closures(trades, refs, trials, chosen, scores)
    portfolio = get("portfolio?poll=1")
    # In portfolioResp, "live" means broker-backed, including Sandbox (web_quotes.go).
    ensure(portfolio["sandbox"] and portfolio["live"] and at(portfolio["validUntil"]) > datetime.now(MSK),
           "Fresh broker-backed Sandbox portfolio required")
    check_journal(trades, get("analytics?group=strategy"))
    ensure({r["strategyID"]: r for r in get(resource)["strategies"]} == refs and source() == version,
           "Engine changed")
    observed = {(r["number"], r["ticker"]) for r in rows}
    pairs = []
    for k in sorted(scores):
        subset = [r for r in rows if (r["number"], r["ticker"]) == k]
        result = dict(number=k[0], ticker=k[1], selected=k in chosen, version=trials[k]["version"],
                      start=trials[k]["start"], end=trials[k]["end"], closed=len(subset),
                      net=summarize(subset)["net"] if subset else "")
        for mode in MODES:
            for cost in PROFIT:
                for field in ("net", "second", "open"):
                    result[f"{mode}.{cost}.{field}"] = scores[k][mode][cost][field]
        pairs.append(result)
    checked = datetime.now(MSK)
    report = dict(checked=checked.isoformat(), source=version, environment="SANDBOX",
                  portfolioTime=portfolio["retrievedAt"], marketValue=portfolio["deposit"],
                  openPositions=[dict(ticker=p["ticker"], quantity=p["qty"]) for p in portfolio["positions"] or []],
                  account=summarize([cash(t) for t in trades]), categories=categories, matchedPairs=len(observed),
                  active=groups(rows), new=groups([r for r in rows if r["period"] == "new"]),
                  forward=forward_sample(rows, checked), historical=historical_summary(scores, chosen),
                  executionAuthorized=False, validatedOOS=False)
    return report, rows, pairs


def save(out, report, rows, pairs):
    out.mkdir(mode=0o700, parents=True, exist_ok=False)
    for name, data in [("closures", rows), ("pairs", pairs)]:
        with (out / (name + ".csv")).open("x", encoding="utf-8-sig", newline="") as f:
            writer = csv.DictWriter(f, fieldnames=list(data[0]), delimiter=";")
            writer.writeheader()
            writer.writerows(data)
    (out / "summary.json").write_text(json.dumps(report, default=str, ensure_ascii=False, indent=2) + "\n")


if __name__ == "__main__":
    cli = argparse.ArgumentParser(description=__doc__)
    cli.add_argument("out", type=Path, help="A new directory for de-identified outputs")
    args = cli.parse_args()
    result, rows, pairs = capture()
    save(args.out, result, rows, pairs)
    print(result["checked"], result["account"], result["categories"])
