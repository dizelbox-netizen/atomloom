"""Read the current Laboratory families and their latest long-only receipts without writes."""
import json
import re
import sqlite3
from collections import Counter
from contextlib import closing
from decimal import Decimal
from pathlib import Path

from search import CAL, ROOT, STATE, save, sha

LAB = ROOT / "research/lab-work"
CARDS = LAB / "strategy-ideas"
REGISTRY = ROOT / "research/2026-12-05-baseline/lab-trials.sqlite3"
ID = re.compile("IDEA-[0-9a-f]{64}")


def readonly(path):
    return sqlite3.connect(path.resolve().as_uri() + "?mode=ro", uri=True, timeout=5)


def current_cards():
    numbers = json.loads((LAB / "strategy-numbers.json").read_bytes())
    edits = {}
    revisions = {}
    for path in (CARDS / "revisions").glob("IDEA-*.json"):
        if not ID.fullmatch(path.stem) or not (CARDS / path.name).is_file():
            continue
        link = json.loads(path.read_bytes())
        revisions[path.stem] = link["version"]
        if link.get("edit"):
            parent = link["parent"]
            if not ID.fullmatch(parent) or parent in edits:
                raise ValueError("invalid or ambiguous revision")
            edits[parent] = path.stem
    with closing(readonly(LAB / "backtests.sqlite3")) as db:
        archived = {r[0] for r in db.execute("select idea from archived_strategy")}
    current = {}
    for family, number in numbers.items():
        idea, seen = family, set()
        while idea in edits:
            if idea in seen:
                raise ValueError("revision cycle")
            seen.add(idea)
            idea = edits[idea]
        if idea not in archived and ID.fullmatch(idea):
            current[idea] = (number, revisions.get(idea, 1))
    return current


def instruments():
    covered = []
    for period in ("early", "late"):
        snapshot = json.loads((CAL / f"inputs-{period}.json").read_bytes())
        covered.append(set.intersection(*(set(m) for m in snapshot["candles"].values())))
    # Additional minute coverage comes from loadStructureInputs in the Go replay.
    return sorted(set.intersection(*covered) | {"SFIN"})


def additional():
    path = STATE / "extra.json"
    if not path.is_file():
        return {}
    raw = path.read_bytes()
    evidence = json.loads(raw)
    dates = set()
    for p in ("early", "late"):
        calendar = json.loads((CAL / f"{p}-130.json").read_bytes())
        dates.update(calendar["warmupDays"] + calendar["days"])
    return {ticker: sha(raw) for ticker, days in evidence["Verified"].items()
            if set(days) == dates and ticker not in evidence["Missing"]
            and all(re.fullmatch("[a-f0-9]{64}", pin) for pin in days.values())}


def valued_result(scores, sessions):
    """Use the same period total as the Laboratory, including a priced open lot."""
    complete = scores.get("completeSessions", 0)
    marked = scores.get("markedSessions", 0)
    if not sessions or complete + marked != sessions:
        return None
    field = "withMarksNetRub" if marked and scores.get("annualSimplePct") is None else "observedNetRub"
    value = scores.get(field)
    if value is None:
        return None
    amount = Decimal(value)
    if not amount.is_finite():
        raise ValueError("non-finite Laboratory result")
    return amount, field == "withMarksNetRub"


def candidates():
    current = current_cards()
    symbols = instruments()
    extra = additional()
    if set(symbols).intersection(extra):
        raise ValueError("overlapping source inventories")
    supported = set(symbols).union(extra)
    counts = Counter()
    results = []
    # Use the compact JSON expression index for discovery. Read and hash the full
    # receipt and specification only for shortlisted pairs, including superseding
    # negative long results. A newer long+short run may not replace long-only.
    with closing(readonly(REGISTRY)) as db:
        shortlist = db.execute("""
            SELECT trial,json_extract(receipt,'$.totals."double-cost-delay".formula')
            FROM factory_minute_screen INDEXED BY lab_minute_catalog_v1
            WHERE json_valid(receipt)""")
        trials = []
        for trial, raw in shortlist:
            if raw:
                score = json.loads(raw)
                if any(Decimal(score.get(field) or "0") > 0 for field in ("observedNetRub", "withMarksNetRub")):
                    trials.append(trial)
        pairs = set()
        for trial in trials:
            idea, symbol = db.execute("select idea,ticker from factory_minute_screen where trial=?", (trial,)).fetchone()
            if idea in current and symbol:
                pairs.add((idea, symbol))
        counts["screenedPairs"] = len(pairs)
        for idea, ticker in sorted(pairs):
            query = db.execute("""
                SELECT s.trial,s.sha256,s.version,p.document,p.sha256,t.result_sha256
                FROM factory_minute_screen s JOIN trial t ON t.id=s.trial
                JOIN specification p ON t.specification=p.id WHERE s.idea=? AND s.ticker=?
                ORDER BY julianday(t.recorded_at) DESC,t.id DESC""", (idea, ticker))
            for trial, pin, version, raw, protocol, result_pin in query:
                spec = json.loads(raw)
                policy = spec["policy"]
                execution = policy["execution"]
                if execution.get("allowShort", execution.get("AllowShort", False)):
                    continue
                if (result_pin != pin or sha(raw) != protocol or spec["ideaID"] != idea
                        or spec["ticker"] != ticker or spec["strategyVersionSHA256"] != version
                        or policy.get("dataKind") != "PREVIOUSLY_VIEWED_HISTORY"):
                    counts["unverifiedProtocol"] += 1
                    break
                receipt, = db.execute("select receipt from factory_minute_screen where trial=?", (trial,)).fetchone()
                report = json.loads(receipt)
                if (sha(receipt) != pin or report["protocolSHA256"] != protocol or report["trialID"] != trial or
                        report["strategyVersionSHA256"] != version or report["ticker"] != ticker or report["ideaID"] != idea
                        or report["executionAuthorized"] is not False or report["validatedOOS"] is not False):
                    counts["unverifiedReceipt"] += 1
                    break
                scores = report["totals"]["double-cost-delay"]["formula"]
                sessions = len(report["days"])
                cap = Decimal(str(execution.get("CapitalRub", execution.get("capitalRub", 0))))
                valued = valued_result(scores, sessions)
                if sessions != len(policy["days"]) or valued is None:
                    counts["incomplete"] += 1
                    break
                net, marked = valued
                if cap <= 0 or net <= 0 or not scores.get("closed"):
                    counts["nonpositiveOrEmpty"] += 1
                    break
                number, revision = current[idea]
                card = (CARDS / (idea + ".json")).read_bytes()
                obj = json.loads(card)
                if obj.get("id") != idea:
                    raise ValueError("card identity mismatch")
                rules = {k: obj[k] for k in ("entryFormula", "exitFormula", "universeFormula", "atomRegistrySHA256", "formulaSources") if k in obj}
                results.append(dict(number=number, revision=revision, idea=idea, version=version,
                                    title=obj["title"], rules=rules, modes={ticker: "long"}, cardSHA256=sha(card),
                                    covered=ticker in supported, source=dict(trial=trial, sha256=pin, closed=scores["closed"],
                                    netRub=str(net), capitalRub=str(cap), pct=str(100 * net / cap), marked=marked,
                                    maxEntries=execution.get("MaxEntries"), entryFrom=execution.get("EntryFrom"),
                                    entryUntil=execution.get("EntryUntil"), orderRub=execution.get("OrderRub"),
                                    start=policy["days"][0], end=policy["days"][-1])))
                counts["positive" if ticker in supported else "missingArchive"] += 1
                break
            else:
                counts["noLong"] += 1
            query.close()
    results.sort(key=lambda s: (-Decimal(s["source"]["pct"]), s["number"], next(iter(s["modes"]))))
    return dict(counts=dict(counts), symbols=symbols, extra=extra, rows=results, executionAuthorized=False, validatedOOS=False)


if __name__ == "__main__":
    rows = candidates()
    save(STATE / "catalog.json", rows)
    print(rows["counts"])
