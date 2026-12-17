"""Compare account-wide entry settings to verified per-pair Laboratory rules, offline."""
import argparse
from collections import Counter
from contextlib import closing
from datetime import datetime, timedelta
from decimal import Decimal as D
import json
import os
from pathlib import Path

from catalog import REGISTRY, readonly, valued_result
from compare import load_roster
from ranking import summarize
from search import DIVIDENDS, PERIODS, file_digest, pack, pins, save, sha, validate
from session import replay_scope, simulate
from stability import MSK, ledger, pairs, remove

FLAGS = dict(dataKind="PREVIOUSLY_VIEWED_HISTORY", executionAuthorized=False, validatedOOS=False)


def verify_trial(db, item, *, discovery=False):
    row = db.execute("""SELECT s.idea,s.ticker,s.version,s.sha256,s.receipt,p.document,p.sha256,t.result_sha256
        FROM factory_minute_screen s JOIN trial t ON s.trial=t.id JOIN specification p ON p.id=t.specification
        WHERE s.trial=?""", (item["trialID"],)).fetchone()
    if not row:
        raise ValueError("missing registered trial")
    idea, symbol, version, digest, receipt, raw, pin, recorded = row
    if ((idea, symbol, version) != (item["idea"], item["ticker"], item["formulaVersion"]) or
            not sha(receipt) == recorded == digest == item["receiptSHA256"] or sha(raw) != pin):
        raise ValueError("different registered receipt or version")
    spec, report = json.loads(raw), json.loads(receipt)
    expected = dict(ideaID=idea, ticker=symbol, strategyVersionSHA256=version)
    if (any(document.get(k) != v for k, v in expected.items() for document in (spec, report))
            or report["protocolSHA256"] != pin or report["trialID"] != item["trialID"]
            or report["executionAuthorized"] is not False or report["validatedOOS"] is not False
            or spec["policy"]["dataKind"] != FLAGS["dataKind"]):
        raise ValueError("invalid Laboratory evidence")
    policy = spec["policy"]["execution"]
    days = spec["policy"]["days"]
    total = report["totals"]["double-cost-delay"]["formula"]
    valued = valued_result(total, len(days))
    threshold = D(0) if discovery else D(8)
    if (valued is None or valued[0] != D(item["stressRub"]) or total["closed"] != item["closed"]
            or not threshold < D(item["stressPct"]) == 100 * valued[0] / D(str(policy["CapitalRub"]))
            or len(report["days"]) != len(days) or (days[0], days[-1], len(days)) !=
            (item["from"], item["through"], item["sessions"])):
        raise ValueError("inconsistent Laboratory totals")
    if (policy.get("allowShort") or policy.get("AllowShort") or policy.get("uncappedEntries")
            or not policy.get("carryPositions") or not 605 <= policy["EntryFrom"] <= policy["EntryUntil"] <= 860
            or policy["MaxEntries"] != 1 or (policy["SessionFrom"], policy["SessionUntil"]) != (600, 868)):
        raise ValueError("unsupported Laboratory session")
    return dict(number=item["number"], ticker=symbol, version=version, revision=item["revision"],
                trialSHA256=digest, protocolSHA256=pin, entryFrom=policy["EntryFrom"], entryUntil=policy["EntryUntil"],
                maxEntries=policy["MaxEntries"], sessionUntil=policy["SessionUntil"], netRub=str(valued[0]),
                pct=item["stressPct"], marked=valued[1], start=days[0], end=days[-1], sessions=len(days))


def evidence(selection, source):
    assigned = {(s["number"], t): s for s in selection["strategies"] for t in s["modes"]}
    if len(assigned) != len(pairs(selection)):
        raise ValueError("duplicate assignment")
    if source["environment"] != "SANDBOX" or source["shortEnabled"] is not False:
        raise ValueError("expected long Sandbox selection")
    verified, seen, missing = {}, set(), {}
    with closing(readonly(REGISTRY)) as db:
        db.execute("BEGIN")
        for item in source["rows"]:
            if item["cohort"] != "stress":
                continue
            key = item["number"], item["ticker"]
            s = assigned.get(key)
            if (key in seen or s is None or (s["version"], s["idea"], s["modes"][key[1]]) !=
                    (item["formulaVersion"], item["idea"], "long")):
                raise ValueError("selection changed or ambiguous")
            seen.add(key)
            if item["basis"] != "minute":
                missing[key] = item["basis"]
                continue
            verified[key] = verify_trial(db, item)
        db.rollback()
    for key in assigned.keys() - seen:
        missing[key] = "outside_selection"
    if not verified:
        raise ValueError("no verified assignments")
    return verified, missing


def bind(selection, protocols, mode):
    if mode not in {"baseline", "clock", "count", "both", "session"}:
        raise ValueError("unknown comparison")
    if set(pairs(selection)) - protocols.keys():
        raise ValueError("unverified assignment")
    if mode == "baseline":
        return selection
    rules = []
    for s in selection["strategies"]:
        windows = {}
        for symbol in s["modes"]:
            p = protocols[s["number"], symbol]
            if p["version"] != s["version"] or p["ticker"] != symbol or p["number"] != s["number"]:
                raise ValueError("unbound protocol")
            windows[symbol] = dict(From=605 if mode == "count" else p["entryFrom"],
                                   Until=1112 if mode == "count" else p["entryUntil"],
                                   MaxEntries=0 if mode == "clock" else p["maxEntries"])
        rules.append(dict(s, entryWindows=windows))
    result = dict(selection, strategies=rules)
    if mode == "session":
        result["studyShortSession"] = True
    return result


def violations(run, windows):
    counts, issues = Counter(), Counter()
    for f in run["Fills"] or []:
        if not f["Entry"]:
            continue
        eligible = datetime.fromisoformat(f["EligibleAt"].replace("Z", "+00:00"))
        if eligible.utcoffset() is None:
            raise ValueError("missing time zone on entry")
        decision = eligible.astimezone(MSK) - timedelta(minutes=run["Delay"])
        key = int(f["strategyID"]), f["Ticker"]
        if key not in windows:
            issues["unknown"] += 1
            continue
        w = windows[key]
        minute = decision.hour * 60 + decision.minute
        counts[key, decision.date()] += 1
        late = not w["From"] <= minute <= w["Until"]
        repeat = w["MaxEntries"] > 0 and counts[key, decision.date()] > w["MaxEntries"]
        issues["outside"] += int(late)
        issues["repeat"] += int(repeat)
        issues["either"] += int(late or repeat)
    return dict(issues)


def audit(run, selection, protocols):
    book = ledger(run, set(pairs(selection)))
    limits = {(s["number"], ticker): w for s in selection["strategies"] for ticker, w in s.get("entryWindows", {}).items()}
    if limits and (set(limits) != set(pairs(selection)) or any(violations(run, limits).values())):
        raise ValueError("simulated entry outside bound conditions")
    full = {k: dict(From=v["entryFrom"], Until=v["entryUntil"], MaxEntries=v["maxEntries"]) for k,v in protocols.items()}
    return dict(winners=book["winners"], closedRub=book["closedRub"], residualShares=book["residualShares"],
                problems=violations(run, full), checks=run["Formula"]["Checks"], controlChecks=run["UnconditionalControl"]["Checks"])


def replay_one(folder, program, selection, period):
    digest = sha(pack(selection))
    engine = file_digest(program)
    output = folder / (digest + "." + period + ".json")
    if output.exists():
        record = json.loads(output.read_bytes())
        data = record["data"]
        if record["engineSHA256"] != engine or sha(pack(data)) != record["sha256"]:
            raise ValueError("bad replay cache")
    else:
        path = folder / (digest + ".selection.json")
        save(path, selection)
        data = simulate(path, period, DIVIDENDS, str(program.resolve()))
    validate(data, selection, period, short_session=selection.get("studyShortSession") is True)
    if not output.exists():
        save(output, dict(sha256=sha(pack(data)), data=data, engineSHA256=engine))
    return data


def simulate_case(cache, engine, selection, protocols):
    raw = [replay_one(cache, engine, selection, p) for p in PERIODS]
    checks = {r["Period"] + str(r["Delay"]): audit(r, selection, protocols) for d in raw for r in d["Runs"]}
    return dict(sha256=sha(pack(selection)), assignments=len(pairs(selection)), checks=checks,
                receipts=[sha(pack(d)) for d in raw], **summarize(raw, joint=True))


def main(args):
    snapshot = load_roster(args.roster)
    base = snapshot["selection"]
    source = args.selection.read_bytes()
    protocols, missing = evidence(base, json.loads(source))
    subset = remove(base, set(missing))
    cases = {k:bind(subset, protocols, k) for k in ("baseline", "clock", "count", "both", "session")}
    cases["active"] = base
    for n, symbol in ((135, "MAGN"), (135, "VKCO")):
        if (n, symbol) in protocols:
            single = remove(subset, set(protocols) - {(n, symbol)})
            cases[symbol] = bind(single, protocols, "session")
    plan = dict(roster=snapshot["sha256"], release=snapshot["release"], source=sha(source), inputs=pins(),
                engine=file_digest(args.engine), protocols=[protocols[k] for k in sorted(protocols)],
                missing=[dict(number=k[0],ticker=k[1],reason=missing[k]) for k in sorted(missing)],
                cases={k:sha(pack(v)) for k,v in cases.items()}, **FLAGS)
    work = args.work.resolve()/sha(pack(plan))
    save(work/"plan.json",plan)
    print("registered", work.name, len(protocols), len(missing), flush=True)
    result = dict(study=work.name, results={}, **FLAGS)
    with replay_scope():
        for name, sel in cases.items():
            row=simulate_case(work/"cache", args.engine, sel, protocols)
            result["results"][name]=row
            print(name,row["flags"],[(k,m["Closed"],m["NetRub"],row["checks"][k]["problems"]) for k,m in row["metrics"].items()],flush=True)
            save(work/"progress.json",result)
    if (pins()!=plan["inputs"] or load_roster(args.roster)!=snapshot or args.selection.read_bytes()!=source
            or file_digest(args.engine)!=plan["engine"]):
        raise ValueError("changed input")
    save(work/"results.json", result)


if __name__ == "__main__":
    cli=argparse.ArgumentParser()
    for key in ("roster","selection","engine","work"):
        cli.add_argument(key,type=Path)
    os.umask(0o077)
    os.nice(12)
    main(cli.parse_args())
