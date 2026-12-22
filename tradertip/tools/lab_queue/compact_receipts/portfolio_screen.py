"""Compare two frozen registries and inspect the affected shared portfolios. No writes to either DB."""
from collections import Counter, defaultdict
from contextlib import closing
import csv
from datetime import datetime
from decimal import Decimal as D
import json
from pathlib import Path
import sys

if not __package__:
    sys.path.insert(0, str(Path(__file__).resolve().parents[3]))

from tools.lab_queue.compact_receipts.screen import (
    PROFIT, REGISTRY, arm, dump, ensure, readonly, sha, wire,
)

CUTOFF = "2026-12-02"
META = """
    SELECT f.rowid, f.idea, f.trial, f.version, f.sha256, t.recorded_at,
           t.specification, t.result_sha256, s.sha256, s.document
    FROM factory_minute_screen f
    LEFT JOIN trial t ON t.id=f.trial
    LEFT JOIN specification s ON s.id=t.specification
    WHERE f.ticker='' AND f.rowid<=? AND f.idea IN
        (SELECT idea FROM factory_minute_screen WHERE ticker='' AND rowid>? AND rowid<=?)
"""


def snapshot(folder):
    bound = json.loads((folder/'bound.json').read_bytes())
    report = json.loads((folder/'screen.json').read_bytes())
    counts = report['counts']
    ensure(sha((folder/'PROTOCOL.md').read_bytes()) == bound['protocol'] == report['protocol']
           and bound['total'] == counts['indexed'] == counts['allRows']
           and not counts['rejected'] and not report['executionAuthorized'] and not report['validatedOOS'],
           'Invalid frozen screen')
    pairs = json.loads((folder/'pairs.json').read_bytes())
    verified = json.loads((folder/'audit.json').read_bytes())['counts']
    ensure(len(pairs)==counts['bothPositive']==verified['verified'] and not verified['unverified'],
           'Missing execution verification')
    current = json.loads((folder/'current.json').read_bytes())
    ensure(len(current)==report['current'], 'Invalid roster')
    for r in pairs:
        ensure(current[r['idea']] == [r['number'],r['revision']] and r['end'] <= CUTOFF,
               'Unmatched revision or time period')
    index = {r['pin']:r for r in pairs}
    ensure(len(index)==len(pairs), 'Duplicate pair receipt')
    return bound, current, index


def stamp(value):
    when = datetime.fromisoformat(value)
    ensure(when.tzinfo is not None, 'Missing registry time zone')
    return when


def newest(attempts):
    # An older result may be inserted later, and an incomplete trial supersedes its predecessor.
    eligible = [a for a in attempts if not a['short']]
    if not eligible:
        return None
    latest = max(stamp(a['time']) for a in eligible)
    matches = [a for a in eligible if stamp(a['time']) == latest]
    ensure(len(matches) == 1, 'Ambiguous last portfolio trial')
    return matches[0]


def coverage(receipt):
    ticks, reasons = Counter(), Counter()
    skipped = 0
    symbols = set(receipt['symbols'])
    ensure(len(symbols)==len(receipt['symbols']) and len(symbols)>1, 'Portfolio symbols')
    ensure(receipt['days'], 'Missing portfolio dates')
    for day in receipt['days']:
        missing = day.get('unavailableEntries') or {}
        ensure(missing.keys() <= symbols and all(isinstance(x,str) and x for x in missing.values()),
               'Unknown symbol or omitted reason')
        skipped += bool(missing)
        ticks.update(missing.keys())
        reasons.update(missing.values())
    report = receipt.get('entryCoverage') or {}
    ensure(report.get('sessions',0)==skipped and (report.get('byTicker') or {})==dict(ticks)
           and all(report.get(k,0)==n for k,n in reasons.items())
           and all(k in ('byTicker','sessions') or reasons[k]==n for k,n in report.items()),
           'Missing-entry totals differ from daily observations')
    return skipped


def decode_meta(row):
    pos, idea, trial, version, pin, when, spec, linked, digest, doc = row
    ensure(linked==pin and sha(doc)==digest, 'Specification or receipt digest')
    s = json.loads(doc)
    p = s['policy']
    ensure(s['id']==spec and s['ideaID']==idea and s['strategyVersionSHA256']==version
           and s['ticker']=='' and p['portfolio'] is True and p['dataKind']=='PREVIOUSLY_VIEWED_HISTORY'
           and all(x[key] is False for x in (s,p) for key in ('executionAuthorized','validatedOOS')),
           'Wrong portfolio scope')
    days = p['days']
    ensure(days and days==sorted(set(days)) and days[-1]<=CUTOFF, 'Calendar')
    policy = p['execution']
    return dict(pos=pos,idea=idea,version=version,pin=pin,trial=trial,time=when,document=digest,
                short=bool(policy.get('allowShort') or policy.get('AllowShort')),
                capital=policy['CapitalRub'],order=policy['OrderRub'],dates=days,until=policy['SessionUntil'])


def evaluate(db, trial, number):
    raw, = db.execute('SELECT receipt FROM factory_minute_screen WHERE trial=? AND rowid=?',
                      (trial['trial'], trial['pos'])).fetchone()
    ensure(sha(raw)==trial['pin'], 'Wrong receipt')
    r = json.loads(raw,parse_float=D)
    ensure(r['schema']=='tradertip-formula-minute-portfolio-v1'
           and r['trialID']==trial['trial'] and r['ideaID']==trial['idea']
           and r['protocolSHA256']==trial['document'] and r['strategyVersionSHA256']==trial['version']
           and r['executionAuthorized'] is False and r['validatedOOS'] is False
           and r['capitalRub']==trial['capital'] and r['capitalRub']>0
           and [day['day'] for day in r['days']]==trial['dates'], 'Trial identity')
    scores = [arm(r, cost) for cost in PROFIT]
    row = dict(number=number, version=trial['version'], receipt=trial['pin'], rowid=trial['pos'],
               start=trial['dates'][0], end=trial['dates'][-1], days=len(trial['dates']),
               symbols=len(r['symbols']), capital=trial['capital'], order=trial['order'], until=trial['until'],
               incompleteEntryDays=coverage(r), complete=all(scores))
    for label, score in zip(('base','stress'),scores,strict=True):
        for field in ('net','closed','open','first','second','exFive'):
            row[label+'_'+field] = score[field] if score else ''
    return row


def pair_row(r):
    row = dict(number=r['number'],symbol=r['symbol'],version=r['version'],receipt=r['pin'],
               capital=r['capital'],days=r['days'],complete=True)
    for label in ('base','stress'):
        for field in ('net','closed','open','first','second','exFive'):
            row[label+'_'+field]=r[label][field]
    return row


def flags(row):
    if not row['complete']:
        return dict(complete=False)
    def both(field):
        return min(D(row[k+'_'+field]) for k in ('base','stress'))
    return dict(complete=True, coverage=row.get('incompleteEntryDays')==0, positive=both('net')>0,
                dates=row['days']>=120, flat=row['base_open']==row['stress_open']==0,
                closes=both('closed')>=20, halves=min(both('first'),both('second'))>0,
                withoutFive=both('exFive')>0, threshold=D(row['base_net'])*100>8*D(row['capital']))


def summarize(rows, *, portfolio=True):
    tests = ('complete','coverage','positive','dates','flat','closes','halves','withoutFive','threshold')
    if not portfolio:
        tests = tuple(x for x in tests if x!='coverage')
    marginal = dict.fromkeys(tests,0)
    cumulative = dict.fromkeys(tests,0)
    for row in rows:
        criteria = flags(row)
        keep = True
        for name in tests:
            passed = criteria.get(name,False)
            keep = keep and passed
            marginal[name] += passed
            cumulative[name] += keep
        row['passed'] = keep
    return dict(count=len(rows),marginal=marginal,cumulative=cumulative,
                advanced=[[r['number'],r.get('symbol','')] for r in rows if r['passed']])


def first_gap(receipt, scenario):
    for day in receipt['days']:
        state = day['scenarios'][scenario]['formula']
        if (state['state'] not in ('COMPLETE','OPEN_POSITION') or state.get('netRub') is None
                or state.get('residualShares') and state.get('markedNetRub') is None):
            return day['day'], state['state'], state.get('reason','')
    return '', '', ''


def breakpoints(db, rows):
    failures = []
    for row in rows:
        if row['complete']:
            continue
        raw, = db.execute('SELECT receipt FROM factory_minute_screen WHERE rowid=?',(row['rowid'],)).fetchone()
        ensure(sha(raw)==row['receipt'], 'Changed failure record')
        receipt = json.loads(raw)
        info = {key:row[key] for key in ('number','rowid','receipt','version')}
        for label,scenario in zip(('base','stress'),PROFIT,strict=True):
            day,state,reason = first_gap(receipt,scenario)
            info.update({label+'_day':day, label+'_state':state, label+'_reason':reason})
        ensure(info['base_day'] or info['stress_day'], 'Unexplained partial result')
        failures.append(info)
    return failures


def scan(db, before, limit, current):
    groups = defaultdict(list)
    counts = Counter()
    for raw in db.execute(META,(limit,before,limit)):
        meta = decode_meta(raw)
        if meta['pos']>before:
            counts['added']+=1
        groups[meta['idea']].append(meta)
    rows = []
    for idea, history in groups.items():
        if idea not in current:
            counts['retired']+=1
            continue
        trial = newest(history)
        if trial is None:
            counts['noLong']+=1
            continue
        counts['newLong' if trial['pos']>before else 'previousLong']+=1
        rows.append(evaluate(db,trial,current[idea][0]))
    ensure(len(groups)==len(rows)+counts['retired']+counts['noLong'], 'Unclassified portfolios')
    return sorted(rows,key=lambda r:r['number']),dict(counts)


def run(old, new, dest):
    previous, _, original = snapshot(old)
    bound, current, fresh = snapshot(new)
    before, limit = previous['limit'], bound['limit']
    ensure(before<limit, 'Snapshot order')
    delta = [pair_row(r) for k,r in fresh.items() if k not in original]
    with closing(readonly(REGISTRY)) as db:
        db.execute('PRAGMA query_only=ON')
        db.execute('PRAGMA temp_store=MEMORY')
        portfolios, counts = scan(db,before,limit,current)
        rows = [r for r in portfolios if r['rowid']>before]
        failures = breakpoints(db, rows)
        added, affected = db.execute("""SELECT count(*),count(distinct idea) FROM factory_minute_screen
            WHERE rowid>? AND rowid<=? AND ticker=''""",(before,limit)).fetchone()
        ensure(added==counts['added'], 'Skipped portfolio')
        for row in delta:
            rid, = db.execute('SELECT rowid FROM factory_minute_screen WHERE sha256=? AND trial=?',
                              (row['receipt'],fresh[row['receipt']]['trial'])).fetchone()
            row['rowid']=rid
            ensure(rid<=limit, 'Wrong boundary')
            if not any(x['number']==row['number'] for x in portfolios):
                ensure(not db.execute("""SELECT 1 FROM factory_minute_screen WHERE rowid<=? AND ticker=''
                    AND idea=? AND version=? LIMIT 1""",(limit,fresh[row['receipt']]['idea'],row['version'])).fetchone(),
                    'Pair has an earlier portfolio outside the affected set')
    older = {(x['idea'],x['symbol']) for x in original.values()}
    report = dict(previous=before,limit=limit,affected=affected,portfolioVersions=counts,
        retained=len(original.keys()&fresh.keys()),displaced=len(original.keys()-fresh.keys()),
        newPairs=summarize(delta,portfolio=False),updatedLong=summarize(rows),allAffected=summarize(portfolios),
        changedPairs=sum((fresh[d['receipt']]['idea'],d['symbol']) in older for d in delta),
        distinctStrategies=len({r['number'] for r in delta}),
        minimumCloses=dict(sorted(Counter(min(x['base_closed'],x['stress_closed']) for x in delta).items())),
        identicalFailures=sum(all(x['base_'+k]==x['stress_'+k] for k in ('day','state','reason')) for x in failures),
        failures={k:dict(Counter(x[k+'_day']+' '+x[k+'_reason'] for x in failures)) for k in ('base','stress')},
        executionAuthorized=False,validatedOOS=False)
    for pair in delta:
        ensure(pair['passed']==fresh[pair['receipt']]['advance'], 'Pair gate changed')
    lookup = {(r['number'],r['version']):r for r in portfolios}
    for pair in delta:
        account = lookup.get((pair['number'],pair['version']))
        pair['portfolio'] = ('absent' if not account else 'incomplete' if not account['complete']
                             else 'gaps' if account['incompleteEntryDays'] else 'passed' if account['passed']
                             else 'positive' if flags(account)['positive'] else 'nonpositive')
    report['matches']=dict(Counter(r['portfolio'] for r in delta))
    dest.mkdir(mode=0o700,exist_ok=False)
    for name, data in [('portfolios',portfolios),('new-pairs',delta),('stops',failures)]:
        with (dest/(name+'.csv')).open('x',encoding='utf-8-sig',newline='') as f:
            if data:
                writer=csv.DictWriter(f,fieldnames=list(data[0]),lineterminator='\n')
                writer.writeheader()
                writer.writerows(data)
    dump(dest/'results.json',report)
    print(wire(report).decode())


if __name__=='__main__':
    run(*map(Path,sys.argv[1:]))
