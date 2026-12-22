"""Read-only queue monitor. Follow the same run across a pause, resume or completion."""
import argparse
import json
import os
import shutil
import sqlite3
import time
from contextlib import closing

if __package__:
    from . import process_cpu
    from .progress import DB, FINAL, SESSION, CHECKED_DATES, report, compare, stage_movement
else:
    import process_cpu
    from progress import DB, FINAL, SESSION, CHECKED_DATES, report, compare, stage_movement


def snapshot(db_path, batch_id=None):
    db = sqlite3.connect(db_path.resolve().as_uri() + "?mode=ro", uri=True, timeout=8)
    try:
        db.execute("PRAGMA query_only=ON")
        db.execute("BEGIN")
        if batch_id is not None:
            batch = db.execute("SELECT id,state,workers FROM batch WHERE id=?", (batch_id,)).fetchone()
            if batch is None:
                raise LookupError("Запуск исчез из реестра")
        else:
            rows = db.execute("SELECT id,state,workers FROM batch WHERE state IN ('running','paused') LIMIT 2").fetchall()
            if len(rows) > 1:
                raise ValueError("Несколько действующих запусков. Укажите номер запуска.")
            batch = rows[0] if rows else db.execute(
                "SELECT id,state,workers FROM batch ORDER BY created DESC, rowid DESC LIMIT 1").fetchone()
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
        targets = {}
        for idx, stage, done, started, idea, target in db.execute("""
            SELECT i.ordinal,i.stage,i.done,t.started_ms,i.idea,i.total FROM item i
            LEFT JOIN item_timing t USING(batch_id,idea)
            WHERE i.batch_id=? AND i.state='running'""", batch[:1]):
            m = SESSION.search(stage or "") or CHECKED_DATES.match(stage or "")
            targets[idea] = target
            jobs[idea] = (idx, started, done, m[1] if m else "", int(m[2]) if m else None,
                          int(m[3]) if m else None)
        return dict(batch=batch[0], observed=now, state=batch[1], workers=batch[2], states=states,
                    latest=last, outcomes24h=day or 0, complete24h=complete or 0, jobs=jobs, targets=targets)
    finally:
        db.close()



def describe(state):
    """Only aggregate steps in active jobs. Unknown totals are not zero-length jobs."""
    result = report(state)
    if state and state['jobs']:
        known = {k: t for k, t in state['targets'].items() if t and t > 0}
        result['activeSteps'] = dict(
            knownJobs=len(known), unknownJobs=len(state['jobs'])-len(known),
            done=sum(state['jobs'][k][2] for k in known), total=sum(known.values()))
    return result


def capacity(ledger, count):
    """Estimate usable space during a run, excluding r807's disk reserve."""
    with closing(sqlite3.connect(ledger.resolve().as_uri() + '?mode=ro', uri=True, timeout=5)) as con:
        try:
            con.execute('PRAGMA query_only=ON')
            con.execute('BEGIN')
            page_size = con.execute('PRAGMA page_size').fetchone()[0]
            free_pages = con.execute('PRAGMA freelist_count').fetchone()[0]
            size = page_size * con.execute('PRAGMA page_count').fetchone()[0]
            sample = con.execute("""
                WITH latest AS MATERIALIZED (
                    SELECT trial,sha256,length(receipt) AS receipt,ticker='' AS portfolio FROM factory_minute_screen
                    ORDER BY rowid DESC LIMIT 400
                )
                SELECT l.portfolio,count(*),sum(l.receipt),sum(coalesce(length(c.chart),0)),sum(length(s.document))
                FROM latest l JOIN trial t ON t.id=l.trial AND t.result_sha256=l.sha256
                JOIN specification s ON t.specification=s.id
                LEFT JOIN factory_minute_chart c ON c.trial=l.trial AND l.sha256=c.result_sha256
                GROUP BY l.portfolio""").fetchall()
        finally:
            con.rollback()
    free = shutil.disk_usage(ledger.parent).free
    reserve = 4 << 30
    limit = 32 << 30
    available = max(0, free - reserve)
    # At the floor the scheduler may suspend before the next write. Free pages
    # are reusable only while the worker can run and the UI can read the file.
    headroom = (min(available, limit - size) + page_size * free_pages
                if free >= reserve and size <= limit else 0)
    n, r, c, s = (sum(row[i] for row in sample) for i in range(1,5))
    scopes = {('portfolios' if flag else 'instruments'): dict(sampleRows=rows, sampleBytes=receipt+chart+spec)
              for flag,rows,receipt,chart,spec in sample}
    projected = round((r+c+s) / n * 32) if n else None
    return dict(freeDiskBytes=free, ledgerBytes=size, uiLimitBytes=limit, freePages=free_pages,
                reserveBytes=reserve, diskAboveReserveBytes=available, uiHeadroomBytes=max(0, limit - size),
                canRun=free >= reserve, canResume=free >= 5 << 30,
                sampleRows=n, reportBytes=r, chartBytes=c, protocolBytes=s, byScope=scopes,
                headroomBytes=headroom,
                example32StepBytes=projected, remainingJobs=count,
                wouldExceedSpaceAtSampleSize=(projected*count>headroom if n else None))


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('--batch')
    parser.add_argument('--seconds', type=int, default=0)
    parser.add_argument('--cpu', action='store_true',
                        help='За тот же интервал измерить загрузку процессов TraderTip в macOS.')
    args = parser.parse_args()
    if args.seconds < 0:
        parser.error('Задайте неотрицательный интервал.')
    if args.cpu and args.seconds < 1:
        parser.error('Для замера процессора задайте --seconds 1 или больше.')
    first = current = snapshot(DB, args.batch)
    result = dict(before=describe(first))
    if first and args.seconds:
        if args.cpu:
            start = process_cpu.sample(DB.parent)
        time.sleep(args.seconds)
        if args.cpu:
            result['cpu'] = process_cpu.usage(start, process_cpu.sample(DB.parent), os.cpu_count())
        current = snapshot(DB, first['batch'])
        result.update(after=describe(current), movement=compare(first,current), byStage=stage_movement(first,current))
    if current:
        count = sum(current['states'].get(k,0) for k in ('running','queued'))
        try:
            result['storage'] = capacity(DB.parents[1]/'2026-12-05-baseline/lab-trials.sqlite3',count)
        except sqlite3.Error:
            result['storage'] = dict(error='Не удалось сверить размер реестра')
    print(json.dumps(result, ensure_ascii=False, indent=2))


if __name__ == '__main__':
    main()
