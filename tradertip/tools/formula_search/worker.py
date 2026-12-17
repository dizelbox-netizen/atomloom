"""Low-priority read-only Laboratory discovery loop. One invocation processes one batch."""
import argparse
import concurrent.futures
import fcntl
import json
import os
import re
import time
from decimal import Decimal

from catalog import candidates, current_cards
from export import export_catalog, publish_csv
from primary import Study, accelerated
from ranking import combine, summarize, table
from session import replay_scope
from search import CAL, STATE, SEED, PERIODS, DIVIDENDS, offline, pack, pins, replay, save, sha, variants
from trading_windows import sma_proposals


def plan_warmup(cases, extra=None):
    calendars = [json.loads((CAL / f"{p}-130.json").read_bytes()) for p in PERIODS]
    if any(len(c["warmupDays"]) != 30 or c["execution"]["historySessions"] != 30 for c in calendars):
        raise ValueError("unexpected reference calendar")
    rules = b"".join(pack(case["rule"]["rules"]) + b"\n" for case in cases.values())
    rows = offline("requirements", stdin=rules).splitlines()
    if len(rows) != len(cases):
        raise ValueError("missing lookback calculation")
    engine = sha((STATE / "bin/replay-long").read_bytes())
    supplemental = sha((STATE / "bin/replay-extra").read_bytes()) if extra else None
    for case, raw in zip(cases.values(), rows):
        info = json.loads(raw)
        if info["version"] != case["rule"]["version"]:
            raise ValueError("lookback revision mismatch")
        if info["history"] > 30:
            case["warmup"] = dict(extendedWarmup=info["history"], warmupEngine=engine)
        symbol = next(iter(case["rule"]["modes"]))
        if extra and symbol in extra:
            case.setdefault("warmup", {}).update(extendedWarmup=max(30, info["history"]),
                                                extraCoverage=extra[symbol], extraEngine=supplemental)


def experiments(catalog, rejected=None):
    by_id = {}
    for row in catalog["rows"]:
        if row["covered"]:
            rule = {k: v for k, v in row.items() if k not in ("source", "covered")}
            by_id.setdefault(row["number"], dict(rule, modes={}))["modes"].update(rule["modes"])
    # Restrict only the entry clock. Exits retain their full original time range.
    clock = "clock.hour_msk >= 11 and (clock.hour_msk < 14 or (clock.hour_msk == 14 and clock.minute_msk <= 20))"
    for n in (121, 103, 85, 68):
        src = by_id.get(n)
        if src and not src["rules"]["entryFormula"].lstrip().startswith("signal("):
            rules = dict(src["rules"], entryFormula=clock + " and (" + src["rules"]["entryFormula"] + ")")
            yield dict(number=910000000+n, parent=n, parentVersion=src["version"], rules=rules,
                       modes=src["modes"], title=f"№{n} · ограничение входа с 11:00 до 14:20 МСК")
    # Neighbourhoods are based on immutable revisions. Retire a neighbourhood
    # if its parent is archived or replaced, even if the old version won.
    seed = {s["number"]: s for s in json.loads(SEED.read_bytes())["strategies"]}
    for rule in variants(seed, catalog["symbols"]):
        parent = rule.get("parent")
        if parent is None or by_id.get(parent, {}).get("version") == rule["parentVersion"]:
            yield rule
    if catalog.get("extra"):
        for rule in variants(seed, sorted(catalog["extra"])):
            if "parent" not in rule:
                yield dict(rule, number=rule["number"] + 1000)
    yield from sma_proposals(catalog, rejected)


def holding_variants(cases, results):
    # Just one generation. Vary only an unambiguous integer holding threshold.
    # Keep the winning symbol, the entry rule, and all stop/profit clauses.
    clause = re.compile(r"\bposition\.age_seconds\s*>=\s*([1-9][0-9]*)(?=\s+(?:and|or)\b|\s*\)|\s*$)")
    for row in results:
        if not row["profitable"] or row["kind"] != "lab":
            continue
        src = cases[row["key"]]["rule"]
        text = src["rules"]["exitFormula"]
        found = list(clause.finditer(text))
        if len(found) != 1 or text.count("position.age_seconds") != 1:
            continue
        value = int(found[0].group(1))
        start, end = found[0].span(1)
        for i, seconds in enumerate((value // 2, value * 2)):
            if not 60 <= seconds <= 180 * 86400:
                continue
            rules = dict(src["rules"], exitFormula=text[:start] + str(seconds) + text[end:])
            n = src["number"]
            yield dict(number=920000000 + 2*n + i, parent=n, parentVersion=src["version"],
                       rules=rules, modes=src["modes"], title=f"№{n} · срок удержания {seconds} с")


def make_plan(catalog, proposals=None):
    generated = proposals is None
    excluded = []
    if proposals is None:
        proposals = list(experiments(catalog, excluded))
    # Keep variations and existing cards separate in the inventory even when
    # the compiler proves two rules identical. Lab identity wins deduplication.
    bases = [r for r in catalog["rows"] if r["covered"]]
    items = bases + proposals
    if not items:
        return {}, excluded
    requests = b"".join(pack(dict(op="compile", rules=s["rules"])) + b"\n" for s in items)
    outputs = offline("formula", stdin=requests).splitlines()
    if len(outputs) != len(items):
        raise ValueError("incomplete compilation")
    cases, verified = {}, set()
    for item, raw in zip(items, outputs):
        compiled = json.loads(raw).get("result", {})
        v = compiled.get("strategyVersionSHA256")
        if not v or v != item.get("version", v) or not set(item["modes"]) <= set(compiled["symbols"]):
            excluded.append({"number": item["number"], "tickers": sorted(item["modes"]), "reason": "formula_version"})
            continue
        for ticker in item["modes"]:
            if "idea" in item:
                verified.add((item["number"], v, ticker))
            elif (generated and 960200000 <= item["number"] < 960500000 and
                  (item["parent"], item["parentVersion"], ticker) not in verified):
                excluded.append({"number":item["number"], "tickers":[ticker], "reason":"sma_parent_version"})
                continue
            key = v + "-" + ticker
            s = {k: item[k] for k in ("number", "title", "rules", "idea", "cardSHA256", "parent", "parentVersion") if k in item}
            s.update(modes={ticker: "long"}, version=v)
            case = cases.setdefault(key, dict(rule=s, ids=[], origins=[]))
            case["ids"].append(s["number"])
            case["origins"].append({k: item[k] for k in ("number", "revision", "idea", "source", "parent", "parentVersion") if k in item})
    plan_warmup(cases, catalog.get("extra"))
    return cases, excluded


def watchlist(account, symbols):
    # A passive second symbol is required by the shared-account simulator.
    # It has no strategy assigned and cannot issue an order.
    names = set(symbols)
    if len(names) == 1:
        names.add("SBER" if "SBER" not in names else "LKOH")
    return dict(account, tickers=sorted(names))


def evaluate(study, account, key, case, *, cached_only=False):
    rule = case["rule"]
    selection = dict(watchlist(account, rule["modes"]), strategies=[rule], **case.get("warmup", {}))
    cached = study.read(selection)
    if cached is None and cached_only:
        return None
    origin, receipts = cached or study.execute(selection)
    kind = "lab" if "idea" in rule else "variant" if "parent" in rule else "new"
    return dict(key=key, ids=case["ids"], ticker=next(iter(rule["modes"])), kind=kind,
                receiptScope=origin, parent=rule.get("parent"), **summarize(receipts))


def ordering(cases):
    # Prioritize the matched-window checks, then interleave other hypotheses
    # with the best remaining historical pairs. Preserve the catalog's ranking.
    agenda = list(cases)
    base = [k for k in agenda if "idea" in cases[k]["rule"]]
    experiments = [k for k in agenda if "idea" not in cases[k]["rule"]]
    ordered = []
    for start in range(0, max(len(base), len(experiments)*3), 3):
        ordered.extend(experiments[start//3:start//3+1])
        ordered.extend(base[start:start+3])
    return ordered


def rank_key(row):
    return not row["candidate"], not row["profitable"], -Decimal(row["worstClosedRub"] or "-Infinity"), row["key"]


def run(batch, workers):
    catalog = candidates()
    account = dict(json.loads(SEED.read_bytes()), strategies=[], tickers=[])
    scope = dict(schema=2, inputs=pins(), dividends=DIVIDENDS, periods=PERIODS, account=account,
                 delays=[2, 5], dailyLoss=.001, attemptSeconds=120, executionAuthorized=False, validatedOOS=False)
    scope = accelerated(scope, STATE)
    study = Study(scope, STATE)
    folder = study.folder
    cases, excluded = make_plan(catalog)
    if not cases:
        raise ValueError("no verified long-only formulas")
    prior = {}
    for k, case in cases.items():
        if "idea" in case["rule"]:
            try:
                cached = evaluate(study, account, k, case, cached_only=True)
                if cached is not None:
                    prior[k] = cached
            except (ValueError, TypeError, KeyError, OSError):
                # The main loop below explicitly records and retries the failure.
                continue
    followups, rejected = make_plan(dict(catalog, rows=[]), list(holding_variants(cases, prior.values())))
    for k, case in followups.items():
        cases.setdefault(k, case)
    excluded.extend(rejected)
    save(STATE / "catalog.json", catalog)
    publish_csv(STATE / "catalog.csv", export_catalog(catalog))
    manifest = dict(scope=scope, cases=cases, excluded=excluded, catalog=sha(pack(catalog)))
    key = sha(pack(manifest))
    path = folder / (key + ".plan.json")
    if not path.exists():
        save(path, manifest)
    ordered = study.prioritize_retries(ordering(cases))
    results, errors, pending = [], {}, []
    retry = folder / "retry.json"
    failures = json.loads(retry.read_bytes()) if retry.exists() else {}
    for k in ordered:
        try:
            cached = prior.get(k) or evaluate(study, account, k, cases[k], cached_only=True)
            if cached is not None:
                results.append(cached)
                failures.pop(k, None)
                continue
        except Exception as exc:
            errors[k] = str(exc)
        if (k in failures and failures[k]["after"] > time.time()
                and failures[k].get("warmup") == cases[k].get("warmup")):
            errors[k] = failures[k]["message"]
        else:
            pending.append(k)
    save(retry, failures)
    status = dict(plan=key, scope=folder.name, started=time.time(), total=len(cases),
                  holdingVariants=sum(k in followups and cases[k] is followups[k] for k in cases),
                  extendedWarmup=sum(case.get("warmup", {}).get("extendedWarmup", 30) > 30 for case in cases.values()),
                  catalog=catalog["counts"], excluded=len(excluded), state="running",
                  executionAuthorized=False, validatedOOS=False)
    resumed = len(results)
    start = time.monotonic()

    def publish():
        status.update(updated=time.time(), done=len(results), errors=len(errors),
                      positive=sum(r["profitable"] for r in results), candidates=sum(r["candidate"] for r in results))
        if study.legacy:
            legacy = sum(r["receiptScope"] == study.legacy.name for r in results)
            status.update(reusedLegacy=legacy, fastCompleted=len(results)-legacy)
        completed = len(results) - resumed
        status.update(resumed=resumed, remaining=len(cases)-len(results)-len(errors))
        if completed >= 4:
            status["estimatedWorkSeconds"] = round((time.monotonic() - start) * status["remaining"] / completed)
        save(STATE / "background.json", status)
    publish_csv(STATE / "ranking.csv", table(sorted(results, key=rank_key)))
    publish()
    with replay_scope(), concurrent.futures.ThreadPoolExecutor(max_workers=workers) as pool:
        tasks = {pool.submit(evaluate, study, account, k, cases[k]): k for k in pending[:batch]}
        for task in concurrent.futures.as_completed(tasks):
            k = tasks[task]
            try:
                results.append(task.result())
                failures.pop(k, None)
                errors.pop(k, None)
            except Exception as exc:
                errors[k] = str(exc)
                failures[k] = {"after": time.time() + 6*3600, "message": str(exc), "warmup": cases[k].get("warmup")}
                save(retry, failures)
            if len(results) % 10 == 0:
                publish_csv(STATE / "ranking.csv", table(sorted(results, key=rank_key)))
            publish()
    save(retry, failures)
    study.check_versions()
    if pins() != scope["inputs"]:
        raise ValueError("research inputs changed while processing")
    results.sort(key=rank_key)
    current = current_cards()
    portfolios = {}
    for flag in ("profitable", "candidate"):
        selected = [cases[r["key"]] for r in results if r[flag]]
        if not selected:
            continue
        # The year under study is development history, so this manifest is
        # eligible only for another simulation, never for live configuration.
        if any("idea" in s["rule"] and s["rule"]["idea"] not in current for s in selected):
            raise ValueError("strategy revisions changed, refresh the catalog")
        selection = combine(account, selected)
        selection = watchlist(selection, [t for s in selection["strategies"] for t in s["modes"]])
        selection = study.actual(selection)
        runs = []
        for period in PERIODS:
            status.update(stage="portfolio", portfolio=flag, period=period, portfolioPairs=len(selected))
            publish()
            runs.append(replay(folder, selection, period, engines=study.engines))
            study.check_versions()
        portfolios[flag] = dict(selection=selection, **summarize(runs, joint=True))
    report = dict(plan=key, dataKind="PREVIOUSLY_VIEWED_HISTORY", executionAuthorized=False, validatedOOS=False,
                  total=len(cases), ranking=results, errors=errors, portfolios=portfolios)
    save(folder / (key + ".ranking.json"), report)
    publish_csv(STATE / "ranking.csv", table(results))
    status["state"] = "waiting" if len(pending)>batch else ("incomplete" if errors else "complete")
    for k in ("stage", "portfolio", "portfolioPairs", "period"):
        status.pop(k, None)
    publish()
    print(json.dumps(status, ensure_ascii=False), flush=True)


def refresh_comparison(out, batch=96, workers=2):
    # This worker never reads from the running dashboard. Only an explicitly
    # captured roster and the isolated replay binaries can participate.
    if not (out/"roster.json").is_file():
        return
    status = dict(state="running", started=time.time(), executionAuthorized=False, validatedOOS=False)
    try:
        from compare import refresh
        # A concurrent refresh owns its progress. Do not overwrite it with
        # either a new start time or a failed status for the lock contender.
        if not refresh(out, batch, workers, on_start=lambda: save(out/"status.json", status)):
            return
        latest = json.loads((out/"latest.json").read_bytes())
        progress = json.loads((out/"review-status.json").read_bytes())
        status.update(state=progress["state"], result=latest)
    except Exception as exc:
        # A failed second pass must not invalidate the primary batch.
        status.update(state="failed", error=str(exc)[:400])
    save(out/"status.json", dict(status, updated=time.time()))
    return status["state"] != "failed"


def review_first(home):
    # A completed base batch may have added variants since the last review.
    # The current plan, not the previous ranking, supplies the new cohort.
    # compare.run independently checks catalog, calendars, binaries and rules.
    try:
        primary = json.loads((home/"background.json").read_bytes())
        review = json.loads((home/"comparison/review-status.json").read_bytes())
        if (primary["state"] not in ("waiting", "incomplete", "complete")
                or not (home/"comparison/roster.json").is_file()):
            return False
        if primary["plan"] == review["sourcePlan"]:
            return review["pending"] > 0
        scope, plan = primary["scope"], primary["plan"]
        if not all(re.fullmatch("[a-f0-9]{64}", k) for k in (scope, plan)):
            return False
        folder = home / scope
        if not (folder / (plan+".ranking.json")).is_file():
            return False
        raw = (folder / (plan+".plan.json")).read_bytes()
        manifest = json.loads(raw)
        return (sha(raw) == plan and sha(pack(manifest["scope"])) == scope
                and manifest["catalog"] == sha((home/"catalog.json").read_bytes()))
    except (OSError, ValueError, KeyError, TypeError):
        return False


def process_batch(batch, workers):
    out = STATE / "comparison"
    reviewed = False
    if review_first(STATE):
        with replay_scope():
            reviewed = refresh_comparison(out, batch, min(workers, 2))
    try:
        with replay_scope():
            run(batch, workers)
    except Exception as exc:
        save(STATE / "background.json", {"state": "failed", "updated": time.time(), "error": str(exc),
                                       "executionAuthorized": False, "validatedOOS": False})
        raise
    if not reviewed:
        with replay_scope():
            refresh_comparison(out, batch, min(workers, 2))

    extra = STATE / "expanded"
    if (extra/"enabled.json").is_file() and not extra.is_symlink():
        try:
            from expanded_service import background
            background(batch, min(workers, 2))
        except Exception as exc:
            # Isolate extension failures even if importing its modules fails.
            save(extra/"status.json", dict(state="failed", updated=time.time(), error=type(exc).__name__,
                                           executionAuthorized=False, validatedOOS=False))


def main():
    args = argparse.ArgumentParser()
    args.add_argument("--batch", type=int, default=96)
    args.add_argument("--workers", type=int, choices=(1,2,3), default=2)
    opts = args.parse_args()
    if opts.batch < 1:
        args.error("batch must be positive")
    os.umask(0o077)
    with (STATE / "worker.lock").open("a") as lock:
        try:
            fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        except BlockingIOError:
            return
        process_batch(opts.batch, opts.workers)


if __name__ == "__main__":
    main()
