"""Read-only incremental review of completed VOL and RV5 M15 long-only trials.

The cache contains derived statistics only. A full scan hashes and reconciles
both the signed receipt and the decompressed chart. Warm reads reuse immutable
registry pins. Use --verify to check the payloads again, including at export.
"""
import argparse
import csv
import gzip
import hashlib
import json
import os
import re
import sqlite3
import tempfile
import time
from collections import Counter
from contextlib import closing
from decimal import Decimal as D
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
LAB = ROOT / "research/lab-work"
QUEUE = LAB / "backtests.sqlite3"
REGISTRY = ROOT / "research/2026-12-05-baseline/lab-trials.sqlite3"
SYMS = 'LKOH SBER GAZP T YDEX TATN NVTK GMKN OZON X5 ROSN VTBR PLZL SNGS MOEX'.split()
COSTS = ("base", "double-cost-delay")
SOURCE = hashlib.sha256(Path(__file__).read_bytes()).hexdigest()
CAPITAL = D(1000000)
ZERO = D(0)


def require(condition, message):
    if not condition:
        raise ValueError(message)


def digest(data):
    return hashlib.sha256(data).hexdigest()


def wire(obj):
    return json.dumps(obj, sort_keys=True, separators=(',', ':'), ensure_ascii=False).encode()


def hashed(data, expected):
    require(digest(data) == expected, "hash mismatch")
    return json.loads(data)


def read_only(p):
    conn = sqlite3.connect(p.resolve().as_uri() + '?mode=ro', uri=True, timeout=7)
    conn.execute("PRAGMA query_only=ON")
    conn.execute("BEGIN")
    return conn


def write(path, data):
    with tempfile.NamedTemporaryFile(dir=path.parent, delete=False) as f:
        f.write(data)
    os.replace(f.name, path)


def amount(x):
    value = D(str(x))
    require(value.is_finite(), "invalid amount")
    return value


def pct(net, capital):
    return str((net * 100 / capital).quantize(D('.000001'))) if capital else ''


def inventory(plan, symbol):
    p, source = plan['protocol'], plan['inputs']
    for day in p['warmupDays'] + p['days']:
        pins = source['candles'][day]
        require(set(pins) <= set(SYMS), "unexpected ticker")
        row = dict(day=day, termsSHA256=source['terms'][day])
        if symbol:
            row['dataSHA256'] = pins.get(symbol, '')
        else:
            row['candles'] = {k: pins.get(k, '') for k in SYMS}
        yield row


def roster(db):
    batch, = db.execute("select id from batch order by state='running' desc,created desc limit 1").fetchone()
    rows = db.execute("""select i.ordinal,i.idea,i.title,coalesce(a.id,''),i.done,i.total
        from item i left join recheck_attempt a using(batch_id,idea)
        where i.batch_id=? and i.state='complete' and (i.title like 'VOL-%' or i.title like 'RV5-%')
        and not exists (select 1 from archived_strategy s where s.idea=i.idea)
        order by i.ordinal""", (batch,))
    jobs = []
    for n, idea, title, attempt, done, total in rows:
        require(done == total == 32 and re.fullmatch('IDEA-[0-9a-f]{64}', idea), 'unexpected scope')
        key = batch + '\0' + idea + ('\0' + attempt if attempt.startswith('refresh:') else '')
        path = LAB / 'backtest-protocols/queue' / (digest(key.encode()) + '.json')
        require(not path.is_symlink(), 'linked plan')
        jobs.append(dict(job=title.split('.')[0], ordinal=n, idea=idea, title=title, attempt=digest(attempt.encode()),
                         planFile=path.name, plan=digest(path.read_bytes())))
    require(jobs and len({x['job'] for x in jobs}) == len(jobs), 'empty or duplicate selection')
    return jobs


def plan_for(job):
    name = job['planFile']
    require(re.fullmatch(r'[0-9a-f]{64}\.json', name) and re.fullmatch('IDEA-[0-9a-f]{64}', job['idea']), 'key')
    path = LAB / 'backtest-protocols/queue' / name
    require(not path.is_symlink(), 'linked plan')
    plan = hashed(path.read_bytes(), job['plan'])
    policy = plan['protocol']
    days = policy['days']
    execution = policy['execution']
    require(policy['portfolio'] and not policy['executionAuthorized'] and not policy['validatedOOS']
            and policy['dataKind'] == 'PREVIOUSLY_VIEWED_HISTORY'
            and days == sorted(set(days)) and len(days) == 328 and days[0] == '2025-12-12'
            and days[-1] == '2026-12-02' and max(policy['warmupDays']) < days[0]
            and not execution.get('allowShort') and not execution.get('AllowShort')
            and plan['compareDirections'] and not plan['CoverageGap'] and not plan['Missing']
            and execution['CapitalRub'] == execution['OrderRub'] == 1000000 and execution['MaxEntries'] == 1
            and [execution[k] for k in ('CommissionBP','HalfSpreadBP','SlipBP','VolumeShare',
                 'SessionFrom','EntryFrom','EntryUntil','SessionUntil')] == [5,4,3,.05,600,615,900,1120],
            'different protocol ' + job['job'])
    return plan


def reconcile(days, outcome, fills, fee):
    """Use execution price for turnover. Commission on both sides only affects net."""
    require(len(days) == len(outcome) == len(fills) > 0, 'different session counts')
    held = parts = bought = closed = wins = 0
    entry = cost = turnover = realized = fees = ZERO
    by_trade = []
    start = ''
    for day, result, trades in zip(days, outcome, fills):
        require(result.get('netRub') is not None and amount(result.get('dividendNetRub', 0)) == 0,
                'missing cash or unsupported dividend ' + day)
        last = -1
        day_net = ZERO
        opened = sold = 0
        for f in trades or ():
            n, price, minute = f['shares'], amount(f['price']), f['minute']
            require(type(n) is int and n > 0 and price > 0 and last < minute
                    and 600 <= minute < 1120 and minute + 1 == f['confirmedMinute']
                    and type(f['buy']) is bool and not f.get('short'), 'invalid fill')
            last = minute
            fees += price * n * fee
            if f['buy']:
                require(held == 0 and not opened, 'multiple entries')
                start, bought, entry = day, n, price
                held, cost, gain, parts = n, price * (1 + fee), ZERO, 0
                opened += 1
            else:
                require(held >= n, 'unmatched sale')
                delta = (price * (1 - fee) - cost) * n
                day_net += delta
                gain += delta
                held -= n
                parts += 1
                if held == 0:
                    turnover += bought * entry
                    realized += gain
                    closed += 1
                    sold += 1
                    wins += int(gain > 0)
                    by_trade.append((start, day, bought, str(entry), parts, str(gain)))
        require(result['entries'] == opened and result['closed'] == sold and result['residualShares'] == held
                and amount(result['netRub']) == day_net, 'cash/quantity mismatch ' + day)
    return dict(closed=closed, wins=wins, fees=str(fees), bought=str(turnover), realized=str(realized),
                turnoverPct=pct(realized, turnover), turnover8=turnover > 0 and realized * 100 > turnover * 8,
                residual=held, trades=by_trade)


def score(report, chart, days, scenario):
    require(days and days == [r['day'] for r in report['days']] and days == sorted(set(days))
            and (chart is None or days == [r['day'] for r in chart['days']]), 'different session dates')
    require(scenario in COSTS, 'unknown cost model')
    items = [r['scenarios'][scenario]['formula'] for r in report['days']]
    total = report['totals'][scenario]['formula']
    complete = sum(row['state'] == 'COMPLETE' for row in items)
    marked = sum(row['state'] == 'OPEN_POSITION' and row.get('markedNetRub') is not None for row in items)
    require(all(row.get('netRub') is not None and amount(row.get('dividendNetRub', 0)) == 0
                and ((row['state'] == 'OPEN_POSITION') == bool(row['residualShares']))
                for row in items), 'missing cash, inconsistent position or unsupported dividend')
    cash = [amount(row['netRub']) for row in items]
    n = sum(row['closed'] for row in items)
    require(complete + marked == len(days) and complete == total['completeSessions']
            and marked == total.get('markedSessions', 0) and n == total['closed']
            and sum(cash) == amount(total['observedNetRub']), 'incomplete or inconsistent daily results')
    rest = items[-1]['residualShares']
    mark = amount(items[-1].get('markedNetRub') or '0')
    net = sum(cash) + mark
    require(net == amount(total.get('withMarksNetRub', total['observedNetRub'])), 'end mark mismatch')
    mid = len(days) // 2
    first = sum(cash[:mid]) + amount(items[mid - 1].get('markedNetRub') or '0')
    second = net - first
    worst = peak = balance = previous = ZERO
    changes = []
    for row, value in zip(items, cash):
        balance += value
        here = balance + amount(row.get('markedNetRub') or '0')
        peak = max(peak, here)
        worst = max(worst, (peak - here) / (CAPITAL + peak))
        changes.append(here - previous)
        previous = here
    trimmed = net - sum(sorted((v for v in changes if v > 0), reverse=True)[:5])
    result = dict(net=str(net), capitalPct=pct(net, CAPITAL), capital8=net * 100 > CAPITAL * 8,
                  first=str(first), second=str(second), without5=str(trimmed), drawdownPct=pct(worst, D(1)),
                  closed=n, residual=rest, stable=n >= 20 and not rest and min(first, second, trimmed, net) > 0)
    if chart is not None:
        fee = D('.0005') if scenario == 'base' else D('.001')
        checked = reconcile(days, items, [(r.get('fills') or {}).get(scenario) for r in chart['days']], fee)
        require(n == checked['closed'] and rest == checked['residual'], 'position count mismatch')
        result.update(checked)
    return result


def identity(job, version, pins):
    return digest(wire([SOURCE, job, version, pins]))


def cache_read(cache, key):
    if not cache or not (cache / (key + '.json')).is_file():
        return None
    path = cache / (key + '.json')
    if path.is_symlink():
        return None
    try:
        data = json.loads(path.read_bytes())
        if digest(wire([key, data['result']])) == data['checksum']:
            return data['result']
    except (ValueError, KeyError, TypeError):
        pass
    return None


def review(db, job, cache=None, verify=False):
    plan = plan_for(job)
    p = plan['protocol']
    impl = plan['worker']['implementationSHA256']
    idea = job['idea']
    record, sig = db.execute('select document,sha256 from specification where id=?', (idea,)).fetchone()
    card = hashed(record, sig)
    version = card['strategyVersionSHA256']
    require(card['title'] == job['title'] and not card['executionAuthorized'] and not card['validatedOOS']
            and card['universeFormula'] == 'bars(15, ' + ', '.join(map(json.dumps, SYMS)) + ')', 'card mismatch')
    query = """select f.trial,f.ticker,f.sha256,t.result_sha256,t.status,s.sha256,c.sha256,c.result_sha256
              from factory_minute_screen f join trial t on f.trial=t.id join specification s on t.specification=s.id
              left join factory_minute_chart c on c.trial=t.id
              where f.idea=? and f.version=? and t.implementation_sha256=? order by f.trial"""
    pins = list(db.execute(query, (idea, version, impl)))
    key = identity(job, sig, pins)
    if not verify:
        result = cache_read(cache, key)
        if result is not None:
            return result, True
    rows = []
    seen = set()
    for trial, sym, result_sig, trial_sig, status, spec_sig, chart_sig, chart_result in pins:
        doc, = db.execute('select s.document from trial t join specification s on t.specification=s.id where t.id=?', (trial,)).fetchone()
        spec = hashed(doc, spec_sig)
        if spec['policy'] != p:
            continue
        require(spec['ticker'] == sym and (not sym or sym in SYMS) and sym not in seen
                and spec['implementationSHA256'] == impl and spec['ideaID'] == idea
                and spec['strategyVersionSHA256'] == version and not spec['validatedOOS']
                and not spec['executionAuthorized'] and spec['inventory'] == list(inventory(plan, sym)),
                'specification mismatch or duplicate ' + job['job'] + ' ' + sym)
        seen.add(sym)
        data, = db.execute('select receipt from factory_minute_screen where trial=?', (trial,)).fetchone()
        r = hashed(data, trial_sig)
        require(trial_sig == result_sig and r['trialID'] == trial and r['ideaID'] == idea
                and r['strategyVersionSHA256'] == version and r['protocolSHA256'] == spec_sig
                and r.get('ticker', '') == sym and not r['executionAuthorized'] and not r['validatedOOS']
                and [x['day'] for x in r['days']] == p['days'], 'receipt identity')
        chart = None
        if sym:
            require(chart_result == result_sig and chart_sig, 'unlinked chart')
            (blob,) = db.execute('select chart from factory_minute_chart where trial=?', (trial,)).fetchone()
            chart = hashed(gzip.decompress(blob), chart_sig)
            require(chart['ticker'] == sym and [x['day'] for x in chart['days']] == p['days'], 'incorrect chart scope')
        else:
            require(r['symbols'] == SYMS and r['capitalRub'] == 1000000, 'portfolio mismatch')
        row = dict(job=job['job'], ordinal=job['ordinal'], ticker=sym or 'portfolio', version=version,
                   receipt=trial_sig, chart=chart_sig or '', status=status)
        for label, cost in zip(('base', 'stress'), COSTS):
            row[label] = score(r, chart, p['days'], cost)
        rows.append(row)
    require(seen == set(SYMS + ['']), 'missing long receipts ' + job['job'])
    if cache:
        write(cache / (key + '.json'), wire(dict(result=rows, checksum=digest(wire([key, rows])))))
    return rows, False


def collect(jobs, cache, verify):
    rows = []
    hits = 0
    for job in jobs:
        try:
            with closing(read_only(REGISTRY)) as db:
                batch, hit = review(db, job, cache, verify)
        except (ValueError, KeyError, TypeError) as e:
            raise ValueError(job['job'] + ' ' + str(e)) from e
        rows.extend(batch)
        hits += int(hit)
    return sorted(rows, key=lambda x: (x['ordinal'], x['ticker'])), hits


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('output', type=Path)
    parser.add_argument('--cache', type=Path)
    parser.add_argument('--verify', action='store_true')
    parser.add_argument('--roster', type=Path)
    args = parser.parse_args()
    os.umask(0o077)
    t = time.monotonic()
    with closing(read_only(QUEUE)) as q:
        jobs = roster(q)
    if args.roster:
        fixed = json.loads(args.roster.read_bytes())
        require(fixed and len({j['idea'] for j in fixed}) == len(fixed) and all(job in jobs for job in fixed), 'changed attempt')
        jobs = fixed
    for folder in [args.output, args.cache]:
        if folder:
            require(not folder.resolve().is_relative_to(ROOT), 'use private storage outside the source tree')
            folder.mkdir(mode=0o700, parents=True, exist_ok=True)
    write(args.output/'roster.json', wire(jobs))
    rows, hits = collect(jobs, args.cache, args.verify)
    write(args.output/'rows.json', wire(rows))
    stats = dict(jobs=len(jobs), receipts=len(rows), hits=hits, elapsed=round(time.monotonic()-t,3),
                 rowsSHA256=digest(wire(rows)), verifiedPayloads=len(jobs)-hits, executionAuthorized=False,
                 validatedOOS=False)
    write(args.output/'run.json', wire(stats))
    print(json.dumps(stats))


if __name__ == '__main__':
    main()
