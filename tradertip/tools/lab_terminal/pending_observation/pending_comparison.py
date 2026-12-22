"""Validate all fills, every additional close, and the four-way comparison."""
from collections import Counter
from copy import deepcopy
from datetime import timedelta
from decimal import Decimal as D
from unittest.mock import patch

from pending_replay import audit, study, partial, ensure, PREV, PROTOCOL, file_digest

MODES = ('baseline', 'partial', 'observed', 'both')
PAIRS = (('observed', 'baseline'), ('both', 'partial'), ('both', 'baseline'))
MINUTE = timedelta(minutes=1)
ap = audit.ap
stamp = ap.pl.stamp


def minutes(trace, signals, fills, pins, watch, relax):
    expected = []
    missing = 0
    occupied = set()
    for s in signals:
        t = s['ticker']
        start = stamp(s['signal'])
        end = start + s['delay'] * MINUTE
        ensure(s['result'] in ('filled', 'expired'), 'unresolved order')
        for i in range(1, s['delay'] + 1):
            at = start + i * MINUTE
            ensure(at not in occupied, 'overlapping orders')
            occupied.add(at)
            begin = at - MINUTE
            day = str(begin.date())
            raw = ap.pl.tape(t, day, pins[day][t]).get(begin.isoformat())
            if not raw or raw[4] <= 0:
                missing += 1
                continue
            expected.append((t, s['opened'], at, end, raw[3], D(s['limit'])))
    for event in (trace['Events'] or []):
        ensure(stamp(event['At']) not in occupied, 'action during pending order')
    for fill in fills:
        ensure(stamp(fill['KnownAt']) not in occupied, 'unexpected concurrent fill')
    observed = trace.get('Pending', [])
    ensure(len(observed) == (len(expected) if watch else 0), 'pending observation coverage')
    allowed = {'rebound_exit', 'profit_exit'}
    if relax:
        allowed.add('partial_recovery_exit')
    ignored = Counter()
    for item, key in zip(observed, expected if watch else [], strict=True):
        actual = (item['Ticker'], item['Opened'], stamp(item['At']), stamp(item['Eligible']),
                  item['Close'], D(str(item['Limit'])))
        ensure(key == actual and 0 < item['Low'] <= item['Close'], 'wrong observation or changed limit')
        if 'Ignored' in item:
            ensure(item['Ignored'] in allowed, 'unknown suppressed signal')
            ignored[item['Ignored']] += 1
    return dict(eligible=len(expected), noTrades=missing, observed=len(observed), ignored=dict(ignored))


def example(trace, signals, fills, ref):
    entry = ref['baseline'][0]
    opened = entry['KnownAt']
    t = entry['Ticker']
    matches = [f for f in fills if f['KnownAt'] == opened and f['Ticker'] == t and f['Entry']]
    if not matches:
        return dict(sameEntry=False)
    buy, = matches
    ensure(all(buy[k] == v for k, v in entry.items()), 'changed example entry')
    sale = next(f for f in fills if not f['Entry'] and stamp(f['KnownAt']) > stamp(opened))
    ensure(sale['Ticker'] == t and sale['Shares'] == buy['Shares'], 'mismatched sale')
    return dict(sameEntry=True, sale=sale['KnownAt'], price=sale['Price'], realized=sale['RealizedNetRub'],
                orders=[{k:s[k] for k in ('signal','kind','limit','result','cause','known')}
                        for s in signals if s['opened'] == opened and s['ticker'] == t],
                observations=[x for x in trace.get('Pending',[]) if x['Opened']==opened and x['Ticker']==t],
                dayClosed=sum(D(f['RealizedNetRub']) for f in fills if f['KnownAt'][:10]==ref['day']))


def results(work):
    ensure(__debug__ and work.parent.as_posix() == '/private/tmp' and work.name.startswith('tt-decline.'), 'workspace')
    prior = study.read(PREV/'partial.json')
    ref = study.read(PREV/'effect.json')
    cases, manifest = study.trial.plan(work/'compare')
    sel = cases['control']
    pin = manifest['selection']['control']
    ensure(pin == prior['selection'] and len(prior['results']) == 8, 'changed universe')
    terms = ap.a.load_terms(work/'compare/terms', sel)
    trace_check = partial.verifier()
    results, case, comparisons = [], {}, []
    for part in study.sim.PERIODS:
        pins = ap.a.ledger.minute_pins(part, sel)
        rows, policy = {}, None
        for label in MODES:
            watch = label in ('observed', 'both')
            relax = label in ('partial', 'both')
            repeat = label+'-repeat' if watch else label
            for name in (label, repeat):
                ensure(study.read(work/name/(pin+'.selection.json')) == sel, 'selection')
            rec = study.fetch(work/label, pin, part)
            again = study.fetch(work/repeat, pin, part)
            path = pin+'.'+part+'.json'
            ensure(rec == again and file_digest(work/label/path)==file_digest(work/repeat/path), 'repeat drift')
            clean = deepcopy(rec['data'])
            if policy is None:
                policy = clean['Policy']
            ensure(clean['Policy'] == policy and len(clean['Runs'])==2, 'policy drift')
            for run in clean['Runs']:
                ensure(run['ReplayBudget'].pop('Pullback')=='limit' and
                       run['ReplayBudget'].pop('Retry')=='active', 'budget')
            ap.a.ledger.audit(clean, sel, part)
            for run, other in zip(rec['data']['Runs'], again['data']['Runs'], strict=True):
                for cost in study.sim.COSTS:
                    delay = run['Delay']
                    old, = [r for r in prior['results'] if (r['period'],r['delay'],r['cost'])==(part,delay,cost)]
                    if not watch:
                        ensure(rec['sha']==(old['sha'] if relax else study.CONTROL[part]), 'control changed')
                    signals = []
                    count, positions = trace_check(run, part, 'active', cost, pins, signals)
                    with patch.object(ap.v,'reason',ap.reason), patch.object(ap.a.ledger,'analyze',return_value=(count,positions)):
                        row, trades = ap.v.compare('active',part,run,other,cost,sel,pins,terms)
                    arm = ap.a.ledger.arm(run,cost)
                    audit.concentration(arm,row,trades)
                    ensure(row['sessions']==(171 if part=='late' else 106) and
                           row['errors']==row['unavailable']==0 and row['closed']==len(trades), 'incomplete ledger')
                    trace = run['EntryBudgetCounts'][cost]['formula']['Trace']
                    fills = arm['Fills'] or []
                    coverage = minutes(trace, signals, fills, pins, watch, relax)
                    cuts = [x for x in signals if x['kind']=='partial_recovery_exit']
                    ensure(relax or not cuts, 'unexpected rule')
                    if (part,delay,cost)==(ref['period'],ref['delay'],ref['cost']):
                        case[label] = example(trace,signals,fills,ref)
                    item = dict(mode=label,period=part,delay=delay,cost=cost,sessions=row['sessions'],
                                net=row['net'],closedRub=row['closedRub'],drawdown=row['drawdownPct'],trades=row['closed'],
                                signals=len(signals),filled=count['protected'],extra=len(cuts),
                                extraFilled=sum(x['result']=='filled' for x in cuts),sha=rec['sha'],
                                fillsSHA=study.sha(study.pack(fills)),**coverage)
                    ensure((label,delay,cost) not in rows, 'duplicate run')
                    results.append(item)
                    rows[label,delay,cost]=item
            print('verified',part,label,flush=True)
        for label,control in PAIRS:
            for delay in (2,5):
                for cost in study.sim.COSTS:
                    x, y = (rows[k,delay,cost] for k in (label,control))
                    delta = [D(str(x[key]))-D(str(y[key])) for key in ('net','closedRub','drawdown')]
                    comparisons.append(dict(mode=label,control=control,period=part,delay=delay,cost=cost,
                        net=delta[0],closed=delta[1],drawdown=delta[2],equalFills=x['fillsSHA']==y['fillsSHA'],
                        worse=delta[0]<0 or delta[1]<0 or delta[2]>0))
    ensure(len(results)==32 and len(comparisons)==24 and set(case)==set(MODES),'incomplete')
    return dict(protocol=PROTOCOL,selection=pin,results=results,comparisons=comparisons,example=case,
                executionAuthorized=False,validatedOOS=False)
