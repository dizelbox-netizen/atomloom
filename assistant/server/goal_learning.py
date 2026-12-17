"""Publish small read snapshots. Training and SQLite imports run outside the scheduler."""
from __future__ import annotations

import asyncio
import fcntl
import re
from datetime import datetime, timezone

from server import goal_program, goals, research_archive, research_models as models


def is_tradertip(doc):
    return (str(doc.get("scope") or "").casefold().startswith("tradertip")
            or "tradertip" in doc["title"].casefold())


def _reports(doc):
    return ((doc.get("run") or {}).get("program") or {}).get("reports", [])


def snapshot(doc):
    groups = ["routing", doc["goal_id"]]
    if is_tradertip(doc):
        groups.append("tradertip")
    sources = {k: models.load(k) for k in groups}
    predictions = {}
    for source in sources.values():
        for k, m in source.get("models", {}).items():
            predictions[k] = {field: m[field] for field in (
                "name", "samples", "train", "validation", "state", "metric", "baseline",
                "loss", "minimum", "cutoff") if field in m}
    items = []
    for k in models.TARGETS:
        if k == "stress" and "tradertip" not in groups:
            continue
        row = predictions.get(k) or models.fit(k, [])
        items.append(dict(key=k, **row))
    return dict(models=items, archive=sources.get("tradertip", {}).get("archive"),
                sources={k: dict(at=v.get("at"), revision=v.get("revision"),
                                 error=models.load(k + "-status").get("error"))
                         for k, v in sources.items()},
                reports=len(_reports(doc)), applied=sum(m["state"] == "active" for m in items))


def _due(key, interval):
    try:
        last = datetime.fromisoformat(models.load(key)["at"])
        return (datetime.now(timezone.utc) - last).total_seconds() > interval
    except (KeyError, TypeError, ValueError):
        return True


def _refresh(key, run):
    try:
        run()
        models.publish(key + "-status", {}, error=None)
    except Exception as exc:
        from server import observability
        models.publish(key + "-status", {}, error=type(exc).__name__)
        observability.record_fail("goal_learning", f"{key}: {type(exc).__name__}")


def refresh():
    docs = [doc for doc in goals.goals_list() if re.fullmatch(r"g-[a-f0-9]{8}", doc.get("goal_id", ""))
            and (doc.get("program") or is_tradertip(doc))]
    if not docs:
        return
    models.directory().mkdir(parents=True, exist_ok=True)
    with (models.directory() / ".train.lock").open("a") as lock:
        try:
            fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        except BlockingIOError:
            return
        for doc in docs:
            gid = doc["goal_id"]
            if not doc.get("program"):
                continue
            if models.load(gid).get("reports") == _reports(doc):
                continue

            def train_goal(doc=doc, gid=gid):
                data = models.research_data(goal_program.history(doc, _reports(doc)))
                models.publish(gid, {k: models.fit(k, rows) for k, rows in data.items()},
                               reports=_reports(doc))
            _refresh(gid, train_goal)
        if _due("routing", 21600):
            _refresh("routing", lambda: models.publish("routing", {
                k: models.fit(k, rows) for k, rows in models.task_data().items()}))
        if any(is_tradertip(doc) for doc in docs) and _due("tradertip", 3600):
            _refresh("tradertip", research_archive.train)


async def run_loop():
    from server import observability
    while True:
        try:
            await asyncio.to_thread(refresh)
        except Exception as exc:
            observability.record_fail("goal_learning", type(exc).__name__)
        await asyncio.sleep(300)
