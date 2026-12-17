"""Repeat the shortlist with a frozen Sandbox configuration, without broker access."""
import argparse
import fcntl
import json
import os
import re
import time
from pathlib import Path
from datetime import datetime, timezone

from capture import account_limits
from catalog import current_cards
from export import publish_csv
from primary import bind, versions
from engine_order import publish_optional as publish_order
from ranking import combine, summarize, table
from search import PERIODS, checked_receipt, pack, pins, replay, replay_engine, save, sha
from snapshot import verified_results
from worker import watchlist
from risk_review import review


def load_roster(path):
    raw = json.loads(path.read_bytes())
    sel = raw["selection"]
    if (raw["sha256"] != sha(pack(sel)) or raw["executionAuthorized"] is not False
            or raw["validatedOOS"] is not False or not sel["strategies"]):
        raise ValueError("invalid frozen roster")
    checked = account_limits(sel)
    if any(sel[k] != expected for k, expected in checked.items()):
        raise ValueError("unsupported account")
    return raw


def adapt(case, binaries):
    if not case.get("warmup"):
        return case
    return dict(case, warmup=bind(case["warmup"], binaries))


def seed_replays(out, scope, engines):
    """A dashboard rebuild alone does not change the offline simulator."""
    pointer = out / "latest.json"
    if not pointer.is_file():
        return 0
    latest = json.loads(pointer.read_bytes())
    old = latest["scope"]
    dest = out / sha(pack(scope))
    if old == dest.name or not re.fullmatch("[0-9a-f]{64}", old):
        return 0
    prior = out / old
    if prior.is_symlink() or dest.is_symlink():
        return 0
    raw = (prior / "comparison.json").read_bytes()
    if sha(raw) != latest["sha256"]:
        return 0
    previous = json.loads(raw)["scope"]
    if sha(pack(previous)) != old or dict(previous, release=scope["release"]) != scope:
        return 0
    copied = 0
    for src in prior.glob("*.selection.json"):
        if src.is_symlink():
            continue
        try:
            selection = json.loads(src.read_bytes())
            key = sha(pack(selection))
            if src.name != key + ".selection.json":
                continue
            _, engine = replay_engine(selection, engines)
            records = {p: checked_receipt(prior / f"{key}.{p}.json", selection, p, engine)
                       for p in PERIODS}
        except (KeyError, ValueError, TypeError):
            continue
        if not all(records.values()):
            continue
        targets = {p: dest / f"{key}.{p}.json" for p in PERIODS}
        if all(path.exists() for path in targets.values()):
            continue
        save(dest / src.name, selection)
        for period, path in targets.items():
            if not path.exists():
                save(path, records[period])
        copied += 1
    return copied


def run(out, source, engines, batch=96, workers=2):
    raw = load_roster(source)
    baseline = raw["selection"]
    state, original, _, plan, results = verified_results()
    binaries = versions(engines)
    scope = dict(schema=1, inputs=plan["scope"]["inputs"], engines=binaries, roster=raw["sha256"],
                 release=raw["release"], executionAuthorized=False, validatedOOS=False)
    folder = out / sha(pack(scope))
    inherited = seed_replays(out, scope, engines)
    account = dict(baseline, tickers=[], strategies=[])
    cases = {k: adapt(item, binaries) for k,item in plan["cases"].items()}
    retries = original/"retry.json"
    failures = json.loads(retries.read_bytes()) if retries.is_file() else {}

    def joint(name, selection):
        receipts = []
        for period in PERIODS:
            current = dict(progress, state="running", updated=time.time(),
                           stage="portfolio", portfolio=name, period=period,
                           portfolioPairs=sum(len(s["modes"]) for s in selection["strategies"]))
            save(folder/"review-status.json", current)
            save(out/"review-status.json", dict(current, scope=folder.name))
            receipts.append(replay(folder, selection, period, engines=engines))
        return dict(selection=selection, receipts=receipts, **summarize(receipts, joint=True))

    reviewed, progress = review(folder, account, cases, results, failures, engines, state["plan"], batch, workers)
    ranked = [r for r in reviewed if r["profitable"]]
    print("review",progress,flush=True)
    portfolios = {"active": joint("active", baseline)}
    for group in ("lab", "all", "strict"):
        rows = [cases[r["key"]] for r in ranked if r["profitable"] and
                (group == "all" or group == "lab" and r["kind"] == "lab" or group == "strict" and r["candidate"])]
        if not rows:
            continue
        sel = combine(account, rows)
        portfolios[group] = joint(group, watchlist(sel, [t for c in rows for t in c["rule"]["modes"]]))
    current = current_cards()
    for rule in baseline["strategies"] + [cases[r["key"]]["rule"] for r in ranked]:
        if "idea" in rule and current.get(rule["idea"], (None,))[0] != rule["number"]:
            raise ValueError("archived or changed strategy")
    if pins() != scope["inputs"] or versions(engines) != binaries or load_roster(source) != raw:
        raise ValueError("inputs changed during comparison")
    progress["updated"] = time.time()
    report = dict(scope=scope, inheritedSelections=inherited, captured=raw["asOf"], updated=datetime.now(timezone.utc).isoformat(),
                  sourcePlan=state["plan"], sourceVerified=len(results), sourceTotal=len(plan["cases"]),
                  sourceBudget=plan["scope"]["account"]["trading"]["maxDailyLoss"],
                  dataKind="PREVIOUSLY_VIEWED_HISTORY", validatedOOS=False, executionAuthorized=False,
                  review=progress, ranking=ranked, portfolios=portfolios)
    def order_progress(label, period, count):
        current=dict(progress,state="running",updated=time.time(),stage="portfolio",portfolio="engine_"+label,
                     period=period,portfolioPairs=count)
        save(folder/"review-status.json",current)
        save(out/"review-status.json",dict(current,scope=folder.name))

    # A larger search can add profitable pairs. Retain each distinct nomination
    # so the earlier portfolio can still be checked without using later winners.
    cohort = sha(pack(sorted(r["key"] for r in ranked)))
    sample = folder / cohort
    if not (sample/"comparison.json").is_file():
        save(sample/"comparison.json", report)
        publish_csv(sample/"shortlist.csv", table(ranked))
    save(folder / "comparison.json", report)
    publish_csv(folder / "shortlist.csv", table(ranked))
    save(out / "latest.json", dict(scope=folder.name, cohort=cohort, sha256=sha(pack(report)), updated=report["updated"],
                                   captured=raw["asOf"], executionAuthorized=False, validatedOOS=False))
    publish_order(out,report,progress=order_progress)
    save(folder/"review-status.json", progress)
    save(out/"review-status.json", dict(progress, scope=folder.name))
    print("results", folder)
    for label, row in portfolios.items():
        print(label, row["flags"], [(t["Closed"], t["NetRub"], t["WithoutBestFiveRub"]) for t in row["metrics"].values()])


def refresh(out, batch=96, workers=2, on_start=None):
    with (out/"comparison.lock").open("a") as lock:
        try:
            fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        except BlockingIOError:
            return False
        if on_start is not None:
            on_start()
        started = time.time()
        try:
            run(out, out/"roster.json", out/"bin", batch, workers)
        except Exception:
            # A failing joint replay must not look like a running pair scan.
            # Keep the previous successful publication and the last pair counts.
            try:
                active = json.loads((out/"review-status.json").read_bytes())
                if active["started"] >= started and re.fullmatch("[a-f0-9]{64}", active["scope"]):
                    folder = out / active.pop("scope")
                    active.update(state="failed", updated=time.time())
                    save(folder/"review-status.json", active)
                    save(out/"review-status.json", dict(active, scope=folder.name))
            except (OSError, ValueError, KeyError, TypeError):
                pass
            raise
        return True


if __name__ == "__main__":
    cli = argparse.ArgumentParser()
    cli.add_argument("directory", type=Path)
    cli.add_argument("--batch",type=int,default=96)
    cli.add_argument("--workers",type=int,choices=(1,2),default=2)
    args = cli.parse_args()
    os.umask(0o077)
    if not refresh(args.directory.resolve(), args.batch, args.workers):
        print("Сравнение уже выполняется.")
