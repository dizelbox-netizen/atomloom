"""Read a consistent queue snapshot twice. A worker heartbeat alone is not progress."""
import argparse
import collections
import datetime as dt
import json
from pathlib import Path
import re
import sqlite3
import time


DB = Path(__file__).resolve().parents[2] / "research/lab-work/backtests.sqlite3"
MSK = dt.timezone(dt.timedelta(hours=3))
FINAL = {"complete", "partial", "waiting_data", "failed", "cancelled"}
SESSION = re.compile(r"^(.*?) · сессии (\d+) из (\d+)")
PREPARATION = "Сверяем минуты с дневными свечами MOEX"
CHECKED_DATES = re.compile(rf"^({re.escape(PREPARATION)}) · проверено дат (\d+) из (\d+)$")


def snapshot(db_path):
    db = sqlite3.connect(db_path.resolve().as_uri() + "?mode=ro", uri=True, timeout=8)
    try:
        db.execute("BEGIN")
        batch = db.execute(
            "SELECT id, state, workers FROM batch ORDER BY state='running' DESC, created DESC LIMIT 1"
        ).fetchone()
        if not batch:
            return None
        states = dict(db.execute("SELECT state,count(*) FROM item WHERE batch_id=? GROUP BY state", batch[:1]))
        if set(states) - FINAL - {"queued", "running", "cancelling"}:
            raise ValueError("Неизвестный статус в очереди")
        now = int(time.time() * 1000)
        last, day, complete = db.execute("""
            SELECT max(t.finished_ms),sum(t.finished_ms>?),
                   sum(t.finished_ms>? AND i.state='complete')
            FROM item i JOIN item_timing t USING(batch_id,idea)
            WHERE i.batch_id=? AND i.state NOT IN ('queued','running','cancelling')""",
            (now-86400000, now-86400000, batch[0])).fetchone()
        jobs = {}
        for idx, stage, done, started, idea in db.execute("""
            SELECT i.ordinal,i.stage,i.done,t.started_ms,i.idea FROM item i
            LEFT JOIN item_timing t USING(batch_id,idea)
            WHERE i.batch_id=? AND i.state='running'""", batch[:1]):
            m = SESSION.search(stage or "") or CHECKED_DATES.match(stage or "")
            jobs[idea] = (idx, started, done, m[1] if m else "", int(m[2]) if m else None,
                          int(m[3]) if m else None)
        return dict(batch=batch[0], observed=now, state=batch[1], workers=batch[2], states=states,
                    latest=last, outcomes24h=day or 0, complete24h=complete or 0, jobs=jobs)
    finally:
        db.close()


def job_delta(previous, current):
    """Classify one uninterrupted attempt. Session counts belong to one named phase only."""
    idx, started, step, stage, n, total = previous
    if not current or current[:2] != (idx, started):
        return "restartedOrLeft", None
    if current[2] > step:
        return "finishedSteps", current[2] - step
    if n is None or current[4] is None or current[2] != step or current[5] != total or not stage or not current[3]:
        return "unknown", None
    if current[3] != stage:
        return "changedPhase", None
    if current[4] < n:
        return "regressedSessions", None
    if current[4] == n:
        return "unchanged", 0
    return ("datesVerified" if stage == PREPARATION else "sessionsOnSameStep"), current[4] - n


def compare(before, after):
    if not before or not after or before["batch"] != after["batch"]:
        return {"comparable": False}
    counts = collections.Counter()
    for key, previous in before["jobs"].items():
        reason, delta = job_delta(previous, after["jobs"].get(key))
        if reason in ("finishedSteps", "sessionsOnSameStep", "datesVerified"):
            counts["advancedJobs"] += 1
            counts[reason] += delta
        else:
            counts[reason] += 1
    return dict(comparable=True, elapsedMs=after["observed"]-before["observed"],
                newJobs=len(after["jobs"].keys()-before["jobs"].keys()), **counts)


def stage_movement(before, after):
    """A stock and a shared account have very different costs per session."""
    if not before or not after or before["batch"] != after["batch"]:
        return {}
    result = {}
    def category(stage):
        if stage == PREPARATION:
            return "preparation"
        return "portfolio" if "общий счёт" in stage else "instrument"

    for name in ("portfolio", "instrument", "preparation"):
        selected = {k for k, row in before["jobs"].items() if row[3] and category(row[3]) == name}
        if not selected:
            continue
        def group(snapshot):
            return dict(snapshot, jobs={k: v for k, v in snapshot["jobs"].items() if k in selected})
        counts = compare(group(before), group(after))
        counts.pop("newJobs")
        result[name] = dict(jobsAtStart=len(selected), **counts)
    return result


def clock(value):
    return dt.datetime.fromtimestamp(value/1000, MSK).isoformat(timespec="seconds") if value else None


def report(state):
    if not state:
        return {"state": "empty"}
    total = sum(state["states"].values())
    done = sum(state["states"].get(k, 0) for k in FINAL)
    bp = 10000 * done // total if total else 0
    next_share = bp // 100 + 1
    target = dict(percent=next_share, outcomesNeeded=(next_share*total+99)//100-done) if total>done else None
    return dict(observed=clock(state["observed"]), state=state["state"], workers=state["workers"],
                states=state["states"], total=total, outcomes=done, nextThreshold=target,
                share=f"{bp//100},{bp%100:02}%" if total else None, lastOutcome=clock(state["latest"]),
                outcomes24h=state["outcomes24h"], complete24h=state["complete24h"])


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description="Проверка очереди Лаборатории без изменения данных")
    parser.add_argument("--seconds", type=int, default=60, help="Интервал между снимками. 0 для одного снимка")
    parser.add_argument("--history-report", type=Path,
                        help="Сводка strategies.csv для проверки закреплённых планов RV5")
    args = parser.parse_args()
    if args.seconds < 0:
        parser.error("Интервал не может быть отрицательным")
    first = snapshot(DB)
    result = {"before": report(first)}
    current = first
    if args.seconds and first and first["state"] == "running":
        time.sleep(args.seconds)
        last = snapshot(DB)
        current = last
        result.update(after=report(last), movement=compare(first, last), byStage=stage_movement(first, last))
    if args.history_report and current:
        if __package__:
            from .history_risk import assess_current
        else:
            from history_risk import assess_current
        result["historyRisk"] = assess_current(DB, args.history_report, current["batch"])
    print(json.dumps(result, ensure_ascii=False, indent=2))
