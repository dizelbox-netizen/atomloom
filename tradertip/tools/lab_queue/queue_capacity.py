"""Estimate remaining minute work by verifying the queued cards against the pinned Go compiler."""
import argparse
from collections import Counter
from contextlib import closing
from datetime import datetime
from pathlib import Path
import json
import os
import sqlite3
import subprocess
import sys
import tempfile

ROOT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(ROOT))
from tools.lab_queue.progress import DB
from tools.lab_queue.watch_batch import capacity
from tools.lab_terminal.storage.stage import stage, SOURCE
from tools.formula_search.completed_pairs import REGISTRY


def query(path):
    db = sqlite3.connect(path.resolve().as_uri() + '?mode=ro', uri=True, timeout=8)
    db.execute('PRAGMA query_only=ON')
    db.execute('BEGIN')
    return db


def capture(db_path=DB, ledger=REGISTRY):
    with closing(query(db_path)) as db:
        batches = db.execute("SELECT id FROM batch WHERE state IN ('running','paused')").fetchall()
        if len(batches) != 1:
            raise ValueError('Для проверки нужен один запущенный или приостановленный расчёт')
        batch = batches[0][0]
        items = db.execute("""
            SELECT i.ordinal,i.idea,i.state,i.done,i.total, coalesce(a.id,''), r.idea IS NOT NULL
            FROM item i LEFT JOIN recheck_attempt a USING(batch_id,idea)
            LEFT JOIN recheck r USING(batch_id,idea)
            WHERE i.batch_id=? AND i.state IN ('running','queued') ORDER BY i.ordinal
        """, (batch,)).fetchall()
    if len({row[0] for row in items}) != len(items) or not items:
        raise ValueError('Нет заданий или номера заданий повторяются')
    with closing(query(ledger)) as db:
        prior = set()
        for start in range(0, len(items), 200):
            keys = [x[1] for x in items[start:start+200]]
            prior.update(x[0] for x in db.execute(
                'SELECT DISTINCT idea FROM factory_minute_screen WHERE idea IN ('+
                ','.join('?' for _ in keys)+')', keys))
    # A historical result for this idea may point to different inputs or versions.
    return batch, [dict(Ordinal=n, ID=key, State=state, Done=done, Total=total,
                        Attempt=attempt, Verify=bool(recheck and not attempt.startswith('refresh:')),
                        AnyEarlierReceipt=key in prior)
                   for n,key,state,done,total,attempt,recheck in items]


def classify(binary, batch, tasks):
    payload = dict(Root=str(ROOT), Batch=batch, Tasks=[
        {k:row[k] for k in ('ID','Attempt','Ordinal')} for row in tasks])
    cmd = ['nice','-n','17','/usr/bin/sandbox-exec','-p',
           '(version 1)(allow default)(deny network*)(deny file-write*)',
           str(binary.resolve()), '-test.run=^TestCapacityInventory$', '-test.timeout=5m']
    res = subprocess.run(cmd, input=json.dumps(payload).encode(), capture_output=True, timeout=320)
    if res.returncode or not res.stdout.endswith(b'\nPASS\n'):
        raise RuntimeError('Компилятор не закончил проверку карточек')
    records = json.loads(res.stdout[:-6])
    if [x['Ordinal'] for x in records] != [r['Ordinal'] for r in tasks]:
        raise ValueError('Порядок карточек изменился')
    for row, result in zip(tasks, records):
        result.update({k:row[k] for k in ('State','Done','Total','Verify','AnyEarlierReceipt')})
    return records


def summarize(rows, storage):
    counts, steps, missing, mixes, intervals, candidates = (Counter() for _ in range(6))
    cohorts, checks = Counter(), Counter()
    for row in rows:
        kind = row['Kind']
        counts[kind] += 1
        if kind == 'unsupported_sources':
            missing.update(row['Missing'])
            mixes['+'.join(row['Missing'])] += 1
        if kind != 'minute':
            continue
        scopes = row['Symbols'] + row['Portfolio']
        if row['Passes'] != 2 or row['Symbols'] < 1 or row['Portfolio'] not in (0,1):
            raise ValueError('Непредусмотренный состав расчёта')
        total = 2 * scopes
        if row['Total'] not in (0,total) or not 0 <= row['Done'] <= total:
            raise ValueError('План и счётчик очереди расходятся')
        remaining = total - row['Done']
        portfolio = sum(row['Done'] < i * scopes for i in (1,2)) if row['Portfolio'] else 0
        steps['instruments'] += remaining - portfolio
        steps['portfolios'] += portfolio
        steps['completed'] += row['Done']
        steps['scheduled'] += total
        intervals[str(row['Minutes'])] += 1
        status = ('pinned' if row['HasPlan'] else 'unplanned')
        status += '/verify' if row['Verify'] else '/calculate'
        status += '/prior' if row['AnyEarlierReceipt'] else '/first'
        cohorts[status] += 1
        # runner.go evaluates any absent receipt before independently verifying it.
        # A second evaluation consumes CPU, but does not write a second receipt.
        if row['Verify']:
            checks['remainingScopes'] += remaining
            if not row['AnyEarlierReceipt']:
                checks['jobsWithoutReceipt'] += 1
                checks['scopesWithoutReceipt'] += remaining
        # replayMinutePlan only enables reuse outside verification. Even then the
        # interval and short checks are necessary, not sufficient.
        elif row['DirectionEligible'] and not row['HasPlan']:
            candidates[status] += 1
    old = storage.get('example32StepBytes')
    pending = steps['instruments'] + steps['portfolios']
    estimate = round(pending * old / 32) if old else None
    by_scope = storage.get('byScope', {})
    stratified = None
    if all(by_scope.get(k, {}).get('sampleRows') for k in ('instruments','portfolios') if steps[k]):
        stratified = round(sum(steps[k]*by_scope[k]['sampleBytes']/by_scope[k]['sampleRows']
                               for k in ('instruments','portfolios') if steps[k]))
    preferred = stratified if stratified is not None else estimate
    gap = None
    if preferred is not None and 'headroomBytes' in storage:
        gap = max(0, preferred - storage['headroomBytes'])
    return dict(total=len(rows), byStatus=counts, blockedBySource=missing, sourceCombinations=mixes,
                minuteByInterval=intervals, minuteCohorts=cohorts, possibleDirectionReuse=candidates,
                minuteSteps=steps, independentVerification=checks,
                recentSample=storage, sameAverageStepBytes=estimate,
                byScopeBytes=stratified, projectedShortfallBytes=gap,
                flat32Bytes=old*len(rows) if old else None)


def compile_probe(work):
    source = stage(work/'r807')
    (source/'capacity_test.go').write_bytes(Path(__file__).with_name('queue_capacity_test.go.in').read_bytes())
    binary = work/'probe.test'
    env = dict(os.environ, GOENV='off', GOWORK='off', GOPROXY='off', GOAUTH='off',
               GOMAXPROCS='2', GOTOOLCHAIN='local', TT_OFFLINE='1')
    subprocess.run(['nice','-n','17','go','test','-p','2','-trimpath','-mod=readonly',
                    '-c','-o',str(binary),'.'], env=env, cwd=source, check=True)
    return binary


def report(binary):
    batch, items = capture()
    rows = classify(binary, batch, items)
    latest, now = capture()
    def keys(records):
        return [(i['Ordinal'], i['ID'], i['Attempt'], i['Verify'], i['State']) for i in records]
    if latest != batch or keys(items) != keys(now):
        raise RuntimeError('За время проверки изменился состав очереди. Повторите замер.')
    for result, item in zip(rows, now):
        for key in ('State','Done','Total','AnyEarlierReceipt'):
            result[key] = item[key]
    stats = summarize(rows, capacity(REGISTRY,len(rows)))
    return dict(asOf=datetime.now().astimezone().isoformat(timespec='seconds'), compiler=SOURCE, **stats), rows


if __name__=='__main__':
    cli = argparse.ArgumentParser(description=__doc__)
    cli.add_argument('--detail', action='store_true', help='Включить обезличенные строки по каждой карточке')
    args = cli.parse_args()
    with tempfile.TemporaryDirectory(prefix='tt-queue-capacity-', dir='/private/tmp') as tmp:
        data, items = report(compile_probe(Path(tmp)))
        if args.detail:
            data['items'] = items
        print(json.dumps(data, ensure_ascii=False, indent=2, sort_keys=True))
