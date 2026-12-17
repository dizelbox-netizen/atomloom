"""Pre-register a sharp-decline experiment. No orders, broker client or edits to Laboratory cards."""
import argparse
import json
import os
import re
from pathlib import Path

from catalog import CARDS, additional, current_cards, instruments
from compare import adapt, load_roster, versions
from ranking import combine, summarize
from search import PERIODS, STATE, offline, pack, pins, replay, save, sha
from session import replay_scope
from worker import make_plan

PARENT = 5762
VERSION = "ac231b97c0d0b1ccec2b12cfb8820179cfbbe46aa6aa4ea7b67a0e40e4095ec7"
FLAGS = dict(dataKind="PREVIOUSLY_VIEWED_HISTORY", validatedOOS=False, executionAuthorized=False)


def original():
    (idea, revision), = [(k, v[1]) for k, v in current_cards().items() if v[0] == PARENT]
    raw = (CARDS / (idea + ".json")).read_bytes()
    card = json.loads(raw)
    fields = ("universeFormula", "entryFormula", "exitFormula", "atomRegistrySHA256", "formulaSources")
    rules = {name: card[name] for name in fields if name in card}
    result = json.loads(offline("formula", stdin=pack(dict(op="compile", rules=rules)) + b"\n"))["result"]
    if (revision != 2 or result["strategyVersionSHA256"] != VERSION or result["minutes"] != 5
            or card["id"] != idea or len(set(result["symbols"])) != 15):
        raise ValueError("the reference strategy changed")
    return dict(number=PARENT, version=VERSION, idea=idea, cardSHA256=sha(raw), title=card["title"],
                rules=rules, modes=dict.fromkeys(result["symbols"], "long"))


def variants(source, symbols, transfer=False):
    # A new version never carries the Laboratory id. The reference on its
    # original universe retains the exact formula text and compiler version.
    rules = dict(source["rules"])
    if transfer:
        rules["universeFormula"] = "bars(5," + ",".join(map(json.dumps, symbols)) + ")"
    elif not set(symbols).issubset(source["modes"]):
        raise ValueError("unexpected symbol in reference")
    modes = dict.fromkeys(symbols, "long")
    if not transfer:
        yield "original", dict(source, modes=modes)
    # Prior close must be in the preceding five-minute interval. Do not carry
    # the previous session's decline to the opening candle after a break.
    clock = "(clock.hour_msk * 60 + clock.minute_msk)"
    consecutive = f"{clock} == lag({clock}, 1) + 5"
    def lagged(field):
        return "lag(" + field.group() + ", 1)"
    previous = re.sub(r"\bbars\.(?:low|close|open)\b", lagged, rules["entryFormula"])
    recovery = ("bars.close > bars.open and bars.close > lag(bars.close, 1) "
                "and bars.close >= (lag(bars.open, 1) + lag(bars.close, 1)) / 2")
    signal = f"({consecutive}) and ({previous}) and ({recovery})"
    wick = ("bars.low <= bars.open * 0.9775 and bars.close >= bars.open * 0.99 "
            "and bars.close < bars.open and bars.close > (bars.high + bars.low) / 2")
    cases = [("original", rules["entryFormula"]), ("recovery", signal), ("wick", wick)]
    for idx, (label, entry) in enumerate(cases):
        if not transfer and not idx:
            continue
        yield label, dict(number=940000000 + 10*int(transfer) + idx, title="M5 · " + label,
                          parent=source["number"], parentVersion=source["version"],
                          rules=dict(rules, entryFormula=entry), modes=modes)


def design(home):
    engines = versions(home / "bin")
    snap = load_roster(home / "roster.json")
    account = dict(snap["selection"], strategies=[], tickers=[])
    source = original()
    extra = additional()
    archive = set(instruments()) | set(extra)
    group = sorted(archive.intersection(source["modes"]))
    other = sorted(archive.difference(source["modes"]))
    if min(len(group), len(other)) < 2:
        raise ValueError("need both groups")
    plans = {}
    for section, symbols in (("base", group), ("transfer", other)):
        for label, request in variants(source, symbols, section == "transfer"):
            cases, rejected = make_plan(dict(rows=[], extra=extra), [request])
            if rejected or len(cases) != len(symbols):
                raise ValueError(("rejected formula", label, rejected))
            rows = [adapt(c, engines) for c in cases.values()]
            selection = dict(combine(account, rows), tickers=symbols)
            rule, = selection["strategies"]
            if (rule["modes"] != dict.fromkeys(symbols, "long") or
                    rule["rules"]["exitFormula"] != source["rules"]["exitFormula"]):
                raise ValueError("changed exits or symbols")
            plans[section + "-" + label] = selection
    return dict(schema=1, inputs=pins(), engines=engines, roster=snap["sha256"], release=snap["release"],
                parent=source["cardSHA256"], missing=sorted(set(source["modes"]) - archive),
                original=group, transfer=other, selections=plans,
                acceptance="Strict score in both universes, both periods, both execution delays", **FLAGS)


def study(work, home):
    plan = design(home)
    root = work / sha(pack(plan))
    save(root/"plan.json", plan)
    print("pre-registered", root.name, len(plan["original"]), len(plan["transfer"]), "missing", plan["missing"], flush=True)
    results = {}
    # Separate processes by universe. Cache reuse within one group is safe.
    for group in ("base", "transfer"):
        with replay_scope():
            for name, sel in plan["selections"].items():
                if not name.startswith(group + "-"):
                    continue
                data = [replay(root, sel, p, engines=home/"bin") for p in PERIODS]
                score = summarize(data, joint=True)
                results[name] = dict(selection=sha(pack(sel)), **score)
                save(root/"progress.json", dict(plan=root.name, results=results, **FLAGS))
                print(name, score["flags"], [(m["Closed"], m["NetRub"]) for m in score["metrics"].values()], flush=True)
    if design(home) != plan:
        raise ValueError("inputs changed during experiment")
    passed = [name for name in ("original", "recovery", "wick")
              if all(results[g + "-" + name]["candidate"] for g in ("base","transfer"))]
    save(root/"results.json", dict(plan=root.name, results=results, passed=passed, **FLAGS))
    return root


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("work", type=Path)
    args = parser.parse_args()
    os.umask(0o077)
    os.nice(12)
    study(args.work.resolve(), STATE/"comparison")
