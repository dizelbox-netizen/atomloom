"""Compare additional late exits at fixed entries. Never pool separate scenarios."""
from collections import Counter, defaultdict
from decimal import Decimal as D
from pathlib import Path
import csv
import gzip
import runpy
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0,str(HERE))
from volume import VolumeBook
from dispatch import account_net, dispatch
from comparison import DOC, PROTOCOL, study

a = runpy.run_path(str(HERE.parent/'protection_fixed/analyze.py'))
check, ts, day, quote = (a[k] for k in ('check','ts','day','quote'))
SRC = a['v']['DOC']
MODES = ('all','first_only','miss_first')
ZERO = D(0)


def ordered_fills(run):
    groups = []
    for f in run['fills']:
        if f['Entry']:
            groups.append([])
        groups[-1].append(f)
    return groups


def consume(book, orders, fills, terms):
    def take(f):
        check(book.take(f['Ticker'],ts(f['SourceMinute']),f['Lot'],f['MinuteVolume'],f['Shares']),
              'insufficient joint volume')
    buy = fills[0]
    take(buy)
    if not orders or orders[-1]['State']!='filled':
        for f in fills[1:]:
            take(f)
        return
    sale = orders[-1]
    at = sale['Due']-60
    symbol = buy['Ticker']
    check(len(fills)==1 or sale['Resolved'] < ts(fills[1]['KnownAt']), 'sale after a reduction')
    check(book.take(symbol,at,terms[day(at)][symbol]['Lot'],sale['Volume'],buy['Shares']),
          'early sale exhausted volume')


def rollup(meta, rows):
    def total(col):
        return sum((r[col] for r in rows), ZERO)
    def diff(before, after):
        return sum(r[after]-r[before] for r in rows)
    out = dict(meta, buys=len(rows), signals=sum(r['signals'] for r in rows),
               eligible=sum(bool(r['signals']) for r in rows),
               originalRub=total('before'), allRub=total('all'), firstOnlyRub=total('first_only'),
               missFirstRub=total('miss_first'), withRetriesRub=diff('first_only','all'),
               withFirstRub=diff('miss_first','all'))
    for field in ('attempts','firstFill','retryPositions','retryFills','missFills','earlyNext',
                  'conflicts','atOpen','exposed','atOpenExposed','missConflicts','missExposed',
                  'retryAfterConflict','afterConflictRub'):
        out[field] = sum(r[field] for r in rows)
    causes = Counter(r['firstState'] for r in rows if r['firstState'])
    out.update({'first_'+k:causes[k] for k in a['STATES'] if k!='filled'})
    check(sum(causes.values())==out['eligible'] and out['firstFill']==causes['filled'], 'first state')
    for name, prior in [('retry','first_only'),('first','miss_first')]:
        relevant = [r for r in rows if r['retryFills']] if name=='retry' else [r for r in rows if r['signals']]
        outcomes = [(r[prior],r['all']) for r in relevant]
        out.update({name+'Better':sum(y>x for x,y in outcomes), name+'Worse':sum(y<x for x,y in outcomes),
                    name+'Equal':sum(x==y for x,y in outcomes),
                    name+'LossToProfit':sum(x<0<y for x,y in outcomes),
                    name+'ProfitToLoss':sum(x>0>y for x,y in outcomes),
                    name+'GainsRub':sum(max(y-x,ZERO) for x,y in outcomes),
                    name+'LossesRub':sum(min(y-x,ZERO) for x,y in outcomes)})
        check(sum(y-x for x,y in outcomes)==diff(prior,'all'), 'unattributed change')
    return out


def one_position(p, name, row, lag, mult, prices, limits, fills, terms, books):
    origin = D(row['originalNet'])
    check(p['Ticker']==row['ticker']==fills[0]['Ticker'] and
          p['Opened']==ts(row['opened'])==ts(fills[0]['KnownAt']) and
          p['Shares']==int(row['shares'])==fills[0]['Shares'] and
          p['Owner']==int(row['strategy'])==int(fills[0]['strategyID']) and
          D(p['Price'])==D(row['entryPrice'])==D(fills[0]['Price']), 'entry key')
    observed = a['execution'](p,name,limits,mult,lag,prices)
    events = p[name]['Signals'] or []
    check(len(events)==int(row['signals']) and len(observed)==int(row['attempts']), 'attempt count')
    r = dict(signals=len(events), before=origin,
             group='open' if int(row['remaining']) else 'loss' if origin<0 else 'other')
    orders = {}
    for policy in MODES:
        trial = dispatch(events,p['Native'] or [],limits,lag,mult,prices,quote,p['Shares'],D(p['Price']),policy)
        consume(books[name,policy],trial,fills,terms)
        orders[policy] = trial
        r[policy] = account_net(trial,origin,p['Accruals'] or [],day)
    all_orders, once, missed = (orders[k] for k in MODES)
    for original, rebuilt in zip(observed,all_orders,strict=True):
        for k,v in original.items():
            check(rebuilt[k]==(D(v) if k in ('Limit','Price','Net') else v),'reconstructed order '+k)
    counts = Counter(x['State'] for x in all_orders)
    check(all(counts[k]==int(row[k]) for k in a['STATES']), 'order categories')
    check(once==all_orders[:1] and r['first_only']-origin==D(row['firstOnly']) and
          r['all']==D(row['afterNet']) and r['all']-origin==D(row['difference']) and
          (ZERO if counts['conflict'] else r['all']-origin)==D(row['conflictFree']), 'fixed controls')
    conflicts = [x for x in all_orders if x['State']=='conflict']
    first = once[0]['State'] if once else ''
    r.update(attempts=len(all_orders), firstState=first, firstFill=int(first=='filled'),
             retryPositions=int(len(all_orders)>1), retryFills=int(len(all_orders)>1 and counts['filled']),
             missFills=sum(x['State']=='filled' for x in missed),
             earlyNext=int(bool(missed) and missed[0]['At']<once[0]['Resolved']),
             conflicts=len(conflicts), atOpen=sum(x['atOpen'] for x in conflicts),
             exposed=sum(x['exposed'] for x in conflicts),
             atOpenExposed=sum(x['atOpen'] and x['exposed'] for x in conflicts),
             missConflicts=sum(x['State']=='conflict' for x in missed),
             missExposed=sum(x['exposed'] for x in missed),
             retryAfterConflict=int(bool(conflicts) and counts['filled']),
             afterConflictRub=r['all']-origin if conflicts else ZERO)
    return r


def scenario(row):
    return row['period'],int(row['delay']),row['cost'],row['mode']


def analyze():
    check(__debug__ and study.file_digest(DOC/'PROTOCOL.md')==PROTOCOL, 'protocol')
    controls, actual, roster, pins, terms = a['inputs'](SRC/'observations.json.gz')
    baseline = defaultdict(list)
    with gzip.open(SRC/'positions.csv.gz','rt') as f:
        for row in csv.DictReader(f):
            baseline[scenario(row)].append(row)
    with (SRC/'effects.csv').open() as f:
        totals = {scenario(r):r for r in csv.DictReader(f)}
    check(baseline.keys()==totals.keys() and len(totals)==16, 'prior scenarios')
    effects, groups, volumes = [], [], []
    for k,control in sorted(controls.items()):
        part, lag, cost = k
        mult = 1 if cost=='base' else 2
        current = actual[k]
        check(current['receipt']==control['pin'], 'control receipt')
        books = {(name,m):VolumeBook() for name in a['NAMES'] for m in MODES}
        anchor = VolumeBook()
        by_name = defaultdict(list)
        buys = ordered_fills(control)
        ledger = a['old']['ledger'](control,roster)
        check(len(ledger)==len(buys)==len(baseline[k+('weak',)])==len(baseline[k+('persistent',)]),'ledger coverage')
        for i,(p,fills) in enumerate(zip(current['positions'],buys,strict=True)):
            def prices(t):
                return a['tape'](pins[part],p['Ticker'],t)
            consume(anchor,[],fills,terms)
            observed, limits = a['candidates'](p,mult,lag,prices)
            for name in a['NAMES']:
                row = baseline[k+(name.lower(),)][i]
                check(observed==int(row['observations']), 'observation count')
                by_name[name].append(one_position(p,name,row,lag,mult,prices,limits,fills,terms,books))
        meta = dict(period=part,delay=lag,cost=cost)
        volumes.append(dict(meta,mode='baseline',policy='baseline',**anchor.stats()))
        for name, rows in by_name.items():
            labels = dict(meta, mode=name.lower())
            out = rollup(labels,rows)
            original = totals[scenario(labels)]
            check(out['originalRub']==D(control['total'])==D(original['originalRub']) and
                  out['allRub']==D(original['fixedRub']) and
                  out['allRub']-out['originalRub']==D(original['fixedChangeRub']) and
                  out['firstOnlyRub']-out['originalRub']==D(original['firstOnlyRub']) and
                  out['allRub']-out['originalRub']-out['afterConflictRub']==D(original['conflictFreeRub']) and
                  out['firstFill']+out['retryFills']==int(original['filled']) and
                  out['conflicts']==int(original['conflict']), 'prior totals')
            effects.append(out)
            for category in ('loss','other','open'):
                groups.append(rollup(dict(labels,group=category),[r for r in rows if r['group']==category]))
            for field in out.keys()-labels.keys():
                check(sum(r[field] for r in groups[-3:])==out[field], 'partition '+field)
            for policy in MODES:
                volumes.append(dict(labels,policy=policy,**books[name,policy].stats()))
        print('Сверены попытки',*k,len(buys),flush=True)
    check(len(effects)==16 and sum(r['buys'] for r in effects)==6432 and len(volumes)==56,'incomplete')
    return {key:a['old']['table'](rows) for key,rows in [('fixed.csv',effects),('groups.csv',groups),('volume.csv',volumes)]}


if __name__=='__main__':
    args = sys.argv[1:]
    check(args in ([],['--save'],['--test']),'arguments')
    for name,body in analyze().items():
        if args==['--save']:
            with (DOC/name).open('xb') as f:
                f.write(body)
        elif not args:
            check((DOC/name).read_bytes()==body,'different '+name)
        elif name=='fixed.csv':
            print('\n'.join(row for row in body.decode().splitlines() if 'late,2,base' in row or row.startswith('period')))
