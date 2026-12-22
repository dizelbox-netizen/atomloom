"""Cross-check every trend decision against the frozen historical minutes and reconcile the full account."""
from collections import Counter
from copy import deepcopy
import csv
from datetime import datetime, timedelta
from decimal import Decimal as D
import gzip
import io
import json
from pathlib import Path
import sys
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).resolve().parent))
from baseline import ap, capture, DOC, ensure, study, trial, workspace
from variant import PROTOCOL

FIXED = capture['DOC']
minute = timedelta(minutes=1)


def trend(bars, decision):
    """Independently bucket forward, from 10:00 until the last closed M5."""
    start = decision.replace(hour=10, minute=0, second=0, microsecond=0)
    stop = decision.replace(minute=decision.minute//5*5)
    ensure(start <= stop <= decision and not decision.second and not decision.microsecond, 'decision clock')
    closes = []
    t = start
    while t < stop:
        last = None
        for i in range(5):
            row = bars.get((t+i*minute).isoformat())
            if row is not None and row[4] > 0:
                last = row[3]
        if last is not None:
            ensure(last > 0, 'bad close')
            closes.append(last)
        t += 5*minute
    if len(closes)<20:
        return 'insufficient'
    # Reproduce the float64 order of addition of the engine (not Python's
    # compensated sum, which may differ exactly on the moving average).
    total = 0.0
    for price in closes[-20:]:
        total += price
    return 'above' if closes[-1] > total/20 else 'not_above'


def output(rows):
    f = io.StringIO(newline='')
    writer = csv.DictWriter(f,fieldnames=list(rows[0]),lineterminator='\n')
    writer.writeheader()
    writer.writerows(rows)
    return f.getvalue().encode()


def controls():
    positions = {}
    with gzip.open(FIXED/'positions.csv.gz','rt') as handle:
        for r in csv.DictReader(handle):
            if r['mode'] != 'weak':
                continue
            key = r['period'], int(r['delay']), r['cost'], r['ticker'], int(r['strategy']), r['opened']
            ensure(key not in positions, 'duplicate control')
            positions[key] = r
    ensure(len(positions)==3216, 'control ledger')
    raw = gzip.decompress((FIXED/'terms.json.gz').read_bytes())
    ensure(study.sha(raw)=='337e3d4bbd2d3eaa05eeaf7fea79562135939a8a2079517172bb6346f3403a5d','terms')
    return positions,json.loads(raw)


def audit(mode, part, run, ref, cost, sel, pins, terms, known):
    signals, shadow = [], {}
    lag = run['Delay']
    retry = run['EntryBudgetCounts'][cost]['formula']['Retry']
    stats, positions = ap.verify_trace(run,part,'active',cost,pins,signals)

    def condition(name, at, ticker, strategy, closed, bars, ts):
        existing = ap.reason(name,at,ticker,strategy,closed,bars,ts)
        if existing:
            return existing
        when = ts+minute
        key = ticker, strategy, when
        ensure(when.timestamp()==at and key not in shadow, 'ambiguous check')
        result = trend(bars,when)
        shadow[key] = result
        return 'sma20' if mode=='trend' and result=='not_above' else ''

    with patch.object(ap.v,'reason',condition), patch.object(ap.a.ledger,'analyze',return_value=(stats,positions)):
        row,trades = ap.v.compare('active',part,run,ref,cost,sel,pins,terms)
    ensure(row['errors']==row['unavailable']==0 and row['sessions']==(171 if part=='late' else 106), 'coverage')
    arm = ap.a.ledger.arm(run,cost)
    concentration = capture['match']['audit'].concentration(arm,row,trades)
    by_state = Counter(shadow.values())
    blocked = sum(c.get('Reason')=='sma20' for c in retry['Checks'] or [])
    ensure(blocked==(by_state['not_above'] if mode=='trend' else 0), 'gate')
    decisions = {}
    for r in retry['Decisions'] or []:
        key = r['Ticker'],r['Number'],datetime.fromisoformat(r['At'])
        ensure(key in shadow and key not in decisions and (mode=='baseline' or shadow[key]!='not_above'),'unverified order')
        decisions[key] = shadow[key]
    taken = []
    for f in arm['Fills'] or []:
        if not f['Entry']:
            continue
        key = f['Ticker'], int(f['strategyID']), datetime.fromisoformat(f['EligibleAt'])-lag*minute
        ensure(key in decisions and key[2] < datetime.fromisoformat(f['KnownAt']), 'no decision')
        net = ''
        if mode=='baseline':
            k = (part,lag,cost,key[0],key[1],f['KnownAt'])
            original = known.pop(k)
            ensure(int(original['shares'])==f['Shares'] and D(original['entryPrice'])==D(str(f['Price'])),'different control')
            net = original['originalNet']
        taken.append(dict(period=part,delay=lag,cost=cost,mode=mode,ticker=key[0],strategy=key[1],at=key[2].isoformat(),
                          opened=f['KnownAt'],shares=f['Shares'],state=decisions[key],originalNet=net))
    ensure(len(taken)==row['entries'] and len(taken)==len({(v['at'],v['ticker']) for v in taken}),'entry count')
    if mode=='baseline':
        ensure(sum(D(v['originalNet']) for v in taken)==D(row['net']),'marked cash')
    metrics = {k:row[k] for k in ('checks','rejected','closed','entries','protected','winners','net','closedRub',
                                  'drawdownPct','gross','executionCosts','residualShares')}
    return dict(period=part,delay=lag,cost=cost,mode=mode,**metrics,eligible=len(shadow),
                noHistory=by_state['insufficient'],blocked=blocked,below=by_state['not_above'],
                buysWithoutHistory=sum(x['state']=='insufficient' for x in taken),
                withoutFiveDays=concentration['withoutFiveDays']),taken


def compare(a,b,original,changed):
    ensure(a['mode']=='baseline' and b['mode']=='trend' and b['blocked'] > 0,'not compared')
    lost = [D(r['originalNet']) for r in original if r['state']=='not_above']
    wins = sum((x for x in lost if x>0),D(0))
    losses = -sum((x for x in lost if x<0),D(0))
    def keys(rows):
        return {(r['ticker'],r['strategy'],r['at']) for r in rows}
    first, second = keys(original),keys(changed)
    ensure(not keys([r for r in original if r['state']=='not_above']) & second, 'refused buy reappeared')
    good = (min(D(b[k]) for k in ('net','closedRub','withoutFiveDays'))>0 and b['closed']>=20 and
            not b['residualShares'] and D(str(b['drawdownPct']))<=D(str(a['drawdownPct'])))
    return dict(period=a['period'],delay=a['delay'],cost=a['cost'],originalEntries=a['entries'],
                fixedSkipped=len(lost),fixedAvoidedLoss=losses,fixedLostProfit=wins,fixedChange=losses-wins,
                fixedNet=D(a['net'])+losses-wins,originalNet=a['net'],changedNet=b['net'],
                sharedChange=D(b['net'])-D(a['net']),sameChoice=len(first&second),
                onlyOriginal=len(first-second),onlyChanged=len(second-first),changedEntries=b['entries'],
                drawdownBefore=a['drawdownPct'],drawdownAfter=b['drawdownPct'],passed=good)


def run(work):
    ensure(__debug__ and study.file_digest(DOC/'PROTOCOL.md')==PROTOCOL, 'protocol')
    known,terms = controls()
    cases,manifest = trial.plan(work/'compare')
    sel = cases['control']
    ensure(manifest['selection']['control']==trial.ASSIGNMENTS,'roster')
    rows,changes,buys,receipts = [],[],[],[]
    for part in study.sim.PERIODS:
        pins = ap.a.ledger.minute_pins(part,sel)
        base,alt,rep = [study.fetch(work/name,trial.ASSIGNMENTS,part) for name in ('baseline','filtered_run','repeat')]
        ensure(base['sha']==trial.CONTROL[part] and alt==rep and base['data']['Policy']==alt['data']['Policy'],'receipt mismatch')
        receipts.append(dict(period=part,baseline=base['sha'],trend=alt['sha'],repeat=rep['sha']))
        for rec in (base,alt):
            clean = deepcopy(rec['data'])
            for item in clean['Runs']:
                ensure(item['ReplayBudget'].pop('Pullback')=='limit' and item['ReplayBudget'].pop('Retry')=='active','policy')
            ap.a.ledger.audit(clean,sel,part)
        for ref,modified in zip(base['data']['Runs'],alt['data']['Runs'],strict=True):
            ensure(ref['Delay']==modified['Delay'],'delay')
            for cost in study.sim.COSTS:
                a,old = audit('baseline',part,ref,ref,cost,sel,pins,terms,known)
                b,new = audit('trend',part,modified,ref,cost,sel,pins,terms,known)
                changes.append(compare(a,b,old,new))
                rows.extend((a,b))
                buys.extend(old+new)
                print('Счёт сверен',part,ref['Delay'],cost,flush=True)
    ensure(len(changes)==8 and not known,'missing control purchases')
    info = dict(protocol=PROTOCOL,selection=trial.ASSIGNMENTS,receipts=receipts,
                program=study.file_digest(work/'filtered/reentry'),original=trial.base.PROGRAM,
                passed=all(v['passed'] for v in changes),executionAuthorized=False,installed=False,validatedOOS=False)
    return {'accounts.csv':output(rows),'comparison.csv':output(changes),
            'purchases.csv.gz':gzip.compress(output(buys),mtime=0),'scope.json':study.pack(info)}


if __name__ == '__main__':
    ensure(sys.argv[1:] in ([],['--save']), 'usage')
    for key,payload in run(workspace()).items():
        if sys.argv[1:]:
            with (DOC/key).open('xb') as f:
                f.write(payload)
        else:
            ensure((DOC/key).read_bytes()==payload,'mismatch '+key)
    print('Все восемь сравнений проверены.')
