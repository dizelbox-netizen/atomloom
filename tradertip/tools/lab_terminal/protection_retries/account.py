"""Validate each native strategy account, every protective order and the two dispatch changes."""
from collections import Counter, defaultdict
from copy import deepcopy
from decimal import Decimal as D
from fractions import Fraction as Q
from pathlib import Path
import csv
import io
import json
import runpy
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
from comparison import DOC, PROTOCOL, VARIANTS, ensure, fixed, study, trial, workdir
from volume import VolumeBook

ap = fixed['ap']
frozen = runpy.run_path(str(HERE.parent/'protection_fixed/analyze.py'))
ts, price = (frozen[k] for k in ('ts', 'quote'))
MODE = ('baseline', *VARIANTS)


def check_offers(offers, label, signals, entries, mult, pins, terms, original):
    allowed = []
    counts = Counter()
    last = {}
    for event in offers:
        tick, begin, at = (event[k] for k in ('Ticker', 'Opened', 'At'))
        key = (tick, begin)
        when = ts(at)
        ensure(key in entries and ts(begin) < when and when > last.get(key, 0), 'missing order origin')
        suppressed = counts[key] != 0 if label == 'first_only' else counts[key] == 0
        ensure(suppressed is event['Omitted'], 'incorrect policy')
        counts[key] += 1
        last[key] = when
        bar = frozen['tape'](pins, tick, when - 60)
        step = D(terms[frozen['day'](when)][tick]['Tick'])
        ensure(bar and bar[4] > 0 and price(bar[3], step, mult) == D(event['Limit']), 'eligible price')
        if not suppressed:
            allowed.append((tick, begin, at, D(event['Limit'])))
    expected = [(s['ticker'], s['opened'], s['signal'], D(s['limit'])) for s in signals]
    ensure(allowed == expected, 'mismatched dispatches')
    # Until the first suppressed event, the account must have exactly the
    # same sequence as the control, including the limit being withheld.
    divergence = next(i for i,x in enumerate(offers) if x['Omitted'])
    previous = [(s['ticker'],s['opened'],s['signal'],D(s['limit'])) for s in original]
    prefix = [(x['Ticker'],x['Opened'],x['At'],D(x['Limit'])) for x in offers[:divergence+1]]
    ensure(prefix==previous[:divergence+1], 'diverged before first omission')
    return len(counts), len(offers)-len(expected)


def inspect(run, part, label, cost, sel, pins, terms, control):
    lag = run['Delay']
    roster = set(study.st.pairs(sel))
    arm = ap.a.ledger.arm(run, cost)
    ledger = ap.a.ledger.ledger(arm, roster, scenario=cost)
    signals = []
    _, positions = ap.verify_trace(run, part, 'active', cost, pins, signals)
    fills = arm['Fills']
    q = {(f['Ticker'], f['KnownAt']): f['Shares'] for f in fills if f['Entry']}
    ensure(len(q) == len(positions) == len(ledger['trades']) + bool(ledger['residual']), 'entry set')
    book = VolumeBook()
    mult = 1 if cost == 'base' else 2
    for f in fills:
        ticker, at = f['Ticker'], ts(f['SourceMinute'])
        bar = frozen['tape'](pins, ticker, at)
        term = terms[frozen['day'](at)][ticker]
        ensure(bar and bar[4] == f['MinuteVolume'] and D(str(bar[0])) == D(str(f['CandleOpen'])) and
               term['Lot'] == f['Lot'] and D(str(f['Tick'])) == D(term['Tick']) and
               book.take(ticker, at, term['Lot'], int(bar[4]), f['Shares']), 'aggregate volume or market terms')
    grouped = defaultdict(list)
    for s in signals:
        k = s['ticker'], s['opened']
        trail = grouped[k]
        ensure(k in q and s['result'] in ('expired', 'filled'), 'unbound signal')
        if trail:
            ensure(trail[-1]['result']=='expired' and
                   ts(s['signal']) >= ts(trail[-1]['signal']) + (lag+1)*60, 'overlap with live order')
        trail.append(s)
    if label != 'baseline':
        items = run['EntryBudgetCounts'][cost]['formula']['Trace']['Offers'] or []
        eligible, omitted = check_offers(items, label, signals, q, mult, pins, terms, control['signals'])
    else:
        eligible, omitted = len(grouped), 0
    retry = [trail for trail in grouped.values() if len(trail)>1]
    if label == 'first_only':
        ensure(not retry, 'a retry was sent')
    prior = Counter(s[0]['cause'] for s in grouped.values() if s[0]['result']=='expired')
    ensure(set(prior) <= {'volume','both','price','no_print'}, 'unknown cause')
    total = D(arm['Formula']['NetRub'])
    record = dict(period=part, delay=lag, cost=cost, mode=label,
                  purchases=len(q), closed=arm['Formula']['Closed'], residualShares=ledger['residualShares'],
                  wins=ledger['winners'], losses=ledger['losers'], winningNetRub=ledger['winsRub'],
                  losingNetRub=ledger['lossesRub'], closedRub=ledger['closedRub'], totalRub=str(total),
                  otherRub=str(total-D(ledger['closedRub'])), feesRub=str(sum(D(f['CommissionRub']) for f in fills)),
                  eligible=eligible, skipped=omitted, attemptedPositions=len(grouped), attempts=len(signals),
                  firstFilled=len(grouped)-sum(prior.values()), firstExpired=sum(prior.values()),
                  retryPositions=len(retry), retryFills=sum(g[-1]['result']=='filled' for g in retry),
                  attemptsAfterFirst=len(signals)-len(grouped), volume=book.stats(), expiration=dict(prior))
    ensure(record['firstFilled']+record['retryFills']==sum(s['result']=='filled' for s in signals), 'fill count')
    if label=='baseline':
        ensure(omitted==0 and eligible==len(grouped), 'control')
    else:
        ensure(eligible == (len(grouped) if label=='first_only' else omitted), 'policy count')
    reduced = dict(mode=label, period=part, delay=lag, cost=cost, total=str(total),
                   closed=ledger['closedRub'], remaining=ledger['residualShares'],
                   fills=[{k:f[k] for k in fixed['match']['SAVE']} for f in fills],
                   signals=[{k:s[k] for k in ('ticker','number','opened','signal','kind','limit','result','known')}
                            for s in signals])
    return record, reduced, frozen['old']['ledger'](reduced, roster)


def impact(control, variant, row, ref):
    """Price the common quantity first, then reconcile the remaining account difference."""
    split = frozen['old']['split']
    count = Counter()
    sums = Counter()
    for key in sorted(control.keys() | variant.keys()):
        old, new = control.get(key), variant.get(key)
        quantity, sale, size, added, removed = split(old, new)
        if quantity:
            count['paired'] += 1
            count['sizeChanged'] += old['shares'] != new['shares']
            count['better' if sale>0 else 'worse' if sale<0 else 'same'] += 1
            count['lossToProfit'] += old['net'] < 0 < new['net']
            count['profitToLoss'] += old['net'] > 0 > new['net']
        else:
            count['added'] += bool(new and new['closed'])
            count['removed'] += bool(old and old['closed'])
        sums.update(dict(sale=sale, size=size, added=added, removed=removed))
    closed = Q(row['closedRub']) - Q(ref['closedRub'])
    total = Q(row['totalRub']) - Q(ref['totalRub'])
    ensure(sum(sums.values()) == closed and count['paired']+count['added']==row['closed']
           and count['paired']+count['removed']==ref['closed'], 'unbalanced attribution')
    sums.update(dict(other=total-closed, mix=sums['added']+sums['removed'], total=total))
    return dict(period=row['period'], delay=row['delay'], cost=row['cost'], mode=row['mode'],
                **{k:count[k] for k in ('paired','sizeChanged','better','worse','same','lossToProfit',
                                        'profitToLoss','added','removed')},
                **{k+'Rub':frozen['number'](v) for k,v in sums.items()})


def compare(work):
    cases, manifest = trial.plan(work/'compare')
    selection = cases['control']
    pin = trial.ASSIGNMENTS
    ensure(manifest['selection']['control']==pin and len(study.st.pairs(selection))==93, 'roster')
    controls, _, _, _, terms = frozen['inputs'](fixed['DOC']/'observations.json.gz')
    references = {}
    effects = []
    rows = []
    receipts = {}
    programs = {}
    for label in MODE:
        dest = work/('compare/bin' if label=='baseline' else 'bin-'+label)
        programs[label] = study.file_digest(dest/'reentry')
        ensure(programs[label]==study.read(dest/'reentry-build.json')['program'], 'program hash')
    ensure(len(set(programs.values())) == 3 and programs['baseline']==trial.base.PROGRAM, 'programs')
    for part in study.sim.PERIODS:
        pins = ap.a.ledger.minute_pins(part,selection)
        control = study.fetch(work/'baseline', pin, part)
        ensure(control['sha']==trial.CONTROL[part], 'control receipt')
        for label in MODE:
            record = study.fetch(work/label,pin,part)
            ensure(record['sha']==study.sha(study.pack(record['data'])) and
                   study.read(work/label/(pin+'.selection.json'))==selection and
                   record['data']['Policy']==control['data']['Policy'], 'unpaired policies')
            if label!='baseline':
                ensure(record==study.fetch(work/(label+'_again'),pin,part) and
                       selection==study.read(work/(label+'_again')/(pin+'.selection.json')), 'repeat')
            receipts[label+'_'+part] = record['sha']
            copy = deepcopy(record['data'])
            for run in copy['Runs']:
                ensure(run['ReplayBudget'].pop('Pullback')=='limit' and run['ReplayBudget'].pop('Retry')=='active','policy')
            ap.a.ledger.audit(copy,selection,part)
            for run in record['data']['Runs']:
                for cost in study.sim.COSTS:
                    key = part, run['Delay'], cost
                    row, reduced, positions = inspect(run,part,label,cost,selection,pins,terms,controls[key])
                    if label == 'baseline':
                        ensure(dict(reduced,pin=record['sha']) == controls[key], 'control fills or signals')
                        references[key] = row, positions
                    else:
                        ref, original = references[key]
                        effects.append(impact(original,positions,row,ref))
                    rows.append(row)
            print('Сверен счёт',part,label,flush=True)
    ensure(len(rows)==24 and len(effects)==16 and len(receipts)==6, 'scenarios')
    return dict(programs=programs, receipts=receipts, rows=rows, effects=effects, protocol=PROTOCOL,
                network=False, installed=False, executionAuthorized=False, validatedOOS=False)


def summarize(data):
    groups = defaultdict(dict)
    for row in data['rows']:
        key = tuple(row[k] for k in ('period','delay','cost'))
        ensure(row['mode'] not in groups[key], 'duplicate result')
        groups[key][row['mode']] = row
    ensure(len(groups)==8,'scenario count')
    output = []
    for key, group in sorted(groups.items()):
        baseline, once, missed = (group[k] for k in MODE)
        output.append(dict(zip(('period','delay','cost'),key),
            buys=baseline['purchases'], firstExpired=baseline['firstExpired'],
            retried=baseline['retryPositions'], filledAfterRetry=baseline['retryFills'],
            initialRub=baseline['totalRub'], firstOnlyRub=once['totalRub'], skippedRub=missed['totalRub'],
            withRetriesRub=D(baseline['totalRub'])-D(once['totalRub']),
            withFirstRub=D(baseline['totalRub'])-D(missed['totalRub']),
            initialLosses=baseline['losses'], firstOnlyLosses=once['losses'], skippedLosses=missed['losses'],
            initialFees=baseline['feesRub'], firstOnlyFees=once['feesRub'], skippedFees=missed['feesRub']))
    f=io.StringIO()
    writer=csv.DictWriter(f,output[0].keys(),lineterminator='\n')
    writer.writeheader()
    writer.writerows(output)
    return f.getvalue().encode()


if __name__=='__main__':
    args=sys.argv[1:]
    ensure(args in ([],['test'],['save'],['check']),'unknown mode')
    data = json.loads((DOC/'native.json').read_bytes()) if args==['check'] else compare(workdir())
    result = {'native.json':(json.dumps(data,indent=2,sort_keys=True)+'\n').encode(), 'native.csv':summarize(data)}
    order = ('period','delay','cost','mode','paired','better','worse','same','lossToProfit','profitToLoss',
             'sizeChanged','added','removed','saleRub','sizeRub','addedRub','removedRub','mixRub','otherRub','totalRub')
    result['entries.csv'] = frozen['old']['table']([{k:x[k] for k in order} for x in data['effects']])
    for filename,raw in result.items():
        if args==['save']:
            with (DOC/filename).open('xb') as out:
                out.write(raw)
        elif args in ([],['check']):
            ensure((DOC/filename).read_bytes()==raw, 'different '+filename)
    print(result['native.csv'].decode(),flush=True)
