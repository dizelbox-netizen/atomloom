"""Replay the frozen December 18 selection using only the original engine formulas."""
from collections import defaultdict
from decimal import Decimal as D
import csv
import gzip
import hashlib
import io
import json
from statistics import median

from tools.formula_search.entry_scope import ensure, preselect
from tools.lab_queue.compact_receipts.screen import PROFIT, arm
from tools.lab_terminal.attribution import ROOT

BASE = ROOT / "docs/ui-audit/evidence"
REVIEW = BASE / "decision-review-2026-12-18"
COMPACT = BASE / "compact-receipts-2026-12-18"
PINS = {
    REVIEW / "assignments.csv": "bbd863b3fe80ef5fe0a1f3ad7444eb79b11e50ebfc838051783a2d5c80c6dde7",
    REVIEW / "assessment.json": "9be45503a904c8d931c6a6a0f1d39d686c1a598a95d504501d161ce740556428",
    REVIEW / "live.json": "2c322e6bf6f39d4fe829344824b0c9130ca96f80b3eae5f189ce04750c623336",
    REVIEW / "report.jsonl.gz": "a85d39330b302d523e6300024fb8f7f32fc73804372ac29fa7959c57c9d396dc",
    COMPACT / "pairs.json": "516752e86a9788ec0cc972e64ffbb04370d602dd430b0768044d8fa61b47695e",
    COMPACT / "session/final/comparison.json": "32d6bff7ef4375a3d1b48b0c6a81c79fdfd13b8b29474d98ff3b20b8600f53bf",
}
MODES = ("control", "shortDay", "reference", "day", "repeat")


def frozen(path):
    raw = path.read_bytes()
    ensure(hashlib.sha256(raw).hexdigest() == PINS[path], f"Changed input {path.name}")
    return raw


def selection(number, ticker, days, arms):
    mid = len(days) // 2
    return preselect([dict(number=number, ticker=ticker, mid=days[mid]["day"],
                           cost=c, mode="reference", first=arms[c]["first"],
                           firstClosed=sum(day["scenarios"][c]["formula"]["closed"]
                                           for day in days[:mid])) for c in PROFIT])


def load_history():
    assignments = list(csv.DictReader(io.StringIO(frozen(REVIEW / "assignments.csv").decode("utf-8-sig")),
                                      delimiter=";"))
    roster = {(int(r["Стратегия"]), r["Акция"]): (r["Версия в движке"], r["Режим"]) for r in assignments}
    ensure(len(roster) == len(assignments) == 108, "Duplicate assignment")
    trials = {}
    for row in json.loads(frozen(COMPACT / "pairs.json")):
        key = row["number"], row["symbol"]
        if roster.get(key) != (row["version"], "long"):
            continue
        ensure(key not in trials and D(row["capital"]) == D(row["order"]) == 1000000, "Control trial")
        trials[key] = row
    clock = {}
    for row in json.loads(frozen(COMPACT / "session/final/comparison.json")):
        if row["compared"]:
            key = row["number"], row["ticker"]
            ensure(key not in clock and row["results"]["control"] is True
                   and row["version"] == trials[key]["version"], "Clock replay")
            clock[key] = row["results"]
    ensure(len(clock) == len(trials) == 101, "Incomplete clock replay")
    scores = defaultdict(dict)
    chosen = set()
    with gzip.GzipFile(fileobj=io.BytesIO(frozen(REVIEW / "report.jsonl.gz"))) as archive:
        for raw in archive:
            row = json.loads(raw, parse_float=D)
            number, ticker, mode = row["Name"].split("/")
            if mode not in ("reference", "day", "repeat"):
                continue
            key = int(number), ticker
            trial, screen = trials[key], row["Screen"]
            days = screen["days"]
            dates = [d["day"] for d in days]
            ensure(not row.get("Failure") and mode not in scores[key] and screen["ticker"] == ticker
                   and not screen["executionAuthorized"] and not screen["validatedOOS"]
                   and screen["strategyVersionSHA256"] == trial["version"]
                   and dates == sorted(set(dates)) and len(dates) == trial["days"]
                   and dates[0] == trial["start"] and dates[-1] == trial["end"], "Engine replay identity")
            arms = {c: arm(screen, c) for c in PROFIT}
            ensure(all(arms.values()), "Incomplete replay")
            scores[key][mode] = arms
            if mode == "reference":
                for c, result in arms.items():
                    prior = clock[key]["longDay"][c]
                    ensure(all(result[k] == D(prior[k]) for k in ("net", "first", "second", "closed", "open", "exFive")),
                           "Reference changed")
                if selection(*key, days, arms):
                    chosen.add(key)
                scores[key]["control"] = dict(zip(PROFIT, (trial["base"], trial["stress"]), strict=True))
                scores[key]["shortDay"] = clock[key]["shortDay"]
    ensure(len(scores) == 93 and all(set(v) == set(MODES) for v in scores.values()), "Missing scenarios")
    prior = json.loads(frozen(REVIEW / "assessment.json"))
    ensure(chosen == set(map(tuple, prior["chosen"])), "Selection differs from December 18")
    return roster, trials, scores, chosen


def compare(scores, keys, field):
    """One result per pair. No pooling the nominal P/L of separate accounts."""
    keys = sorted(keys)
    ensure(keys, "Empty group")
    stats = {}
    previous = None
    for mode in MODES:
        values = {k: [D(scores[k][mode][c][field]) for c in PROFIT] for k in keys}
        stress = {k: v[1] for k, v in values.items()}
        positive = {k for k, v in values.items() if min(v) > 0}
        ticks = {k[1] for k in keys}
        leave_one_out = [median(v for k, v in stress.items() if k[1] != ticker)
                         for ticker in ticks] if len(ticks) > 1 else []
        row = dict(pairs=len(keys), tickers=len(ticks), positiveBoth=len(positive),
                   baseMedian=median(v[0] for v in values.values()), stressMedian=median(stress.values()),
                   stressMin=min(stress.values()), stressMax=max(stress.values()),
                   stressPositive=sum(v > 0 for v in stress.values()),
                   stressMedianWithoutOneTicker=[min(leave_one_out), max(leave_one_out)] if leave_one_out else [])
        if previous:
            delta = [stress[k] - previous[0][k] for k in keys]
            row.update(stressWorse=sum(d < 0 for d in delta), medianStressChange=median(delta),
                       lostPositive=len(previous[1] - positive), gainedPositive=len(positive - previous[1]))
        stats[mode] = row
        previous = stress, positive
    return stats


def historical_summary(scores, chosen):
    return {field: {label: compare(scores, keys, field) for label, keys in
                    [("all", set(scores)), ("selected", chosen), ("others", set(scores) - chosen)]}
            for field in ("net", "second")}
