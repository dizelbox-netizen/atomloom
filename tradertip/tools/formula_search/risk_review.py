"""Resume a complete second pass. Prior search results set priority, never eligibility."""
import concurrent.futures
import json
import time
from collections import Counter

from export import publish_csv
from ranking import summarize, table
from session import replay_scope
from search import PERIODS, pack, replay, save, sha
from worker import ordering, rank_key, watchlist


def priority(cases, prior, failures):
    positive = [r["key"] for r in prior if r["profitable"]]
    sensitive = [r["key"] for r in prior if r["budgetSensitive"] and not r["profitable"]]
    retries = [k for k in failures if k in cases]
    return list(dict.fromkeys(positive + retries + sensitive + ordering(cases)))


def single(account, case):
    rule = case["rule"]
    return dict(watchlist(account,rule["modes"]),strategies=[rule],**case.get("warmup",{}))


def review(folder, account, cases, prior, failures, engines, plan_hash, batch, workers, *, runner=None):
    if batch < 1 or workers not in (1,2):
        raise ValueError("unsupported batch or concurrency")
    ordered = priority(cases, prior, failures)
    manifest = dict(account=account, plan=plan_hash, cases=cases, order=ordered,
                    executionAuthorized=False, validatedOOS=False)
    study = sha(pack(manifest))
    manifest_file = folder/(study+".review.json")
    if not manifest_file.exists() or sha(manifest_file.read_bytes()) != study:
        save(manifest_file,manifest)
    retry = folder/"retry.json"
    errors = json.loads(retry.read_bytes()) if retry.is_file() else {}
    selected = {k:single(account,cases[k]) for k in ordered}
    hashes = {k:sha(pack(s)) for k,s in selected.items()}
    errors = {k:v for k,v in errors.items() if hashes.get(k)==v["selection"]}
    started = time.time()
    done, todo = [], []

    def check(k):
        case = cases[k]
        rule = case["rule"]
        receipts = [(runner or replay)(folder,selected[k],p,engines=engines) for p in PERIODS]
        kind = "lab" if "idea" in rule else "variant" if "parent" in rule else "new"
        return dict(key=k, ids=case["ids"], kind=kind, ticker=next(iter(rule["modes"])),
                    parent=rule.get("parent"), **summarize(receipts))

    def failed(k, exc):
        errors[k] = dict(selection=hashes[k], message=str(exc)[:400], retryAfter=time.time()+1800)
        save(retry, errors)

    for k in ordered:
        if k in errors and errors[k]["retryAfter"]>started:
            continue
        if all((folder/(hashes[k]+"."+p+".json")).is_file() for p in PERIODS):
            try:
                done.append(check(k))
                errors.pop(k,None)
            except Exception as exc:
                failed(k,exc)
        else:
            todo.append(k)
    resumed = len(done)

    def publish(state):
        progress = dict(state=state, digest=study, sourcePlan=plan_hash, started=started, updated=time.time(),
                        limit=account["trading"]["maxDailyLoss"], total=len(cases), done=len(done),
                        errors=len(errors), pending=len(cases)-len(done)-len(errors), resumed=resumed,
                        positive=sum(r["profitable"] for r in done), candidates=sum(r["candidate"] for r in done),
                        issues=dict(Counter(issue for r in done for issue in r["flags"])),
                        executionAuthorized=False, validatedOOS=False)
        save(folder/"review-status.json",progress)
        save(folder.parent/"review-status.json",dict(progress,scope=folder.name))
        return progress

    publish("running")
    with replay_scope(), concurrent.futures.ThreadPoolExecutor(max_workers=workers) as pool:
        tasks = {pool.submit(check,k):k for k in todo[:batch]}
        for task in concurrent.futures.as_completed(tasks):
            k = tasks[task]
            try:
                done.append(task.result())
                errors.pop(k,None)
            except Exception as exc:
                failed(k,exc)
            if len(done)%20==0:
                publish_csv(folder/"review.csv",table(sorted(done,key=rank_key)))
            publish("running")
    done.sort(key=rank_key)
    save(retry,errors)
    publish_csv(folder/"review.csv",table(done))
    save(folder/"review-results.json",dict(study=study,ranking=done,executionAuthorized=False,validatedOOS=False))
    summary = publish("waiting" if len(todo)>batch else ("incomplete" if errors else "complete"))
    return done, summary
