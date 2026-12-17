"""Different strategies can have the same results. Only a fill ledger proves identical executions."""
from collections import Counter, defaultdict
from datetime import datetime, timezone, timedelta
from decimal import Decimal, DecimalException

from search import pack, sha, PERIODS

TAGS = tuple(p + str(d) for p in PERIODS for d in (2, 5))
FIELDS = ('From', 'Through', 'Sessions', 'Warmup', 'Closed', 'Entries', 'ClosedNetRub', 'NetRub',
          'WithoutBestFiveRub', 'MaxDrawdownPct', 'ClosedExecutionCostRub', 'controlNetRub')
MSK = timezone(timedelta(hours=3))


def canonical(number):
    # Decimal.normalize() silently rounds numbers beyond the current context precision.
    if not number.is_finite():
        raise ValueError('non-finite value')
    if not number:
        return '0'
    sign, digits, exponent = number.as_tuple()
    raw = ''.join(map(str, digits))
    compact = raw.rstrip('0')
    return ('-' if sign else '') + compact + 'E' + str(exponent + len(raw) - len(compact))


def result_key(ticker, metrics, *, with_control=True):
    """Ignore trial IDs. Include dates, costs, control, open position and both stress delays."""
    if not ticker or set(metrics) != set(TAGS):
        raise ValueError('expected a ticker and four scenarios')
    rows = []
    for tag in TAGS:
        row = metrics[tag]
        numbers = [Decimal(row[k]) for k in FIELDS[6:]]
        if any(not x.is_finite() for x in numbers):
            raise ValueError('non-finite comparison value')
        rows.append([row[k] for k in FIELDS[:6]] + [canonical(x) for x in (numbers if with_control else numbers[:-1])])
    return sha(pack([ticker, rows]))


def counts(rows):
    keys = Counter(result_key(r['ticker'], r['metrics'], with_control=False) for r in rows)
    with_controls = {result_key(r['ticker'], r['metrics']) for r in rows}
    stocks = Counter(r['ticker'] for r in rows)
    return dict(pairs=len(rows), tickers=len(stocks), distinctSummaries=len(keys),
                distinctIncludingControl=len(with_controls),
                repeatedSummaries=len(rows) - len(keys), largestGroup=max(keys.values(), default=0),
                mostPairsOnOneTicker=max(stocks.values(), default=0))


def summary(report, scope, matches):
    if not matches:
        return dict(state='snapshot_changed')
    try:
        review = report['review']
        if review['state'] != 'complete' or review['pending'] or review['errors']:
            return dict(state='incomplete')
        rows = report['ranking']
        if (sha(pack(report['scope'])) != scope or report['dataKind'] != 'PREVIOUSLY_VIEWED_HISTORY'
                or any(d[k] is not False for d in (report, report['scope'], review)
                       for k in ('executionAuthorized', 'validatedOOS'))
                or review['sourcePlan'] != report['sourcePlan'] or review['done'] != review['total']
                or len(rows) != review['positive'] or len({r['key'] for r in rows}) != len(rows)
                or any(r['profitable'] is not True or r['kind'] not in ('lab', 'new', 'variant') for r in rows)
                or sum(r['candidate'] is True for r in rows) != review['candidates']):
            raise ValueError('inconsistent comparison')
        return dict(state='complete', basis='SUMMARY_METRICS_ONLY', executionAuthorized=False,
                    validatedOOS=False, all=counts(rows), laboratory=counts([r for r in rows if r['kind']=='lab']),
                    strictCandidates=review['candidates'])
    except (KeyError, TypeError, ValueError, AttributeError, DecimalException, OverflowError):
        return dict(state='unverified')


def normalized(fill):
    minute = datetime.fromisoformat(fill['SourceMinute'])
    if (minute.tzinfo is None or minute.second or minute.microsecond or fill['Buy'] != fill['Entry']):
        raise ValueError('invalid side or granularity')
    return (fill['Ticker'], minute.astimezone(MSK).isoformat(), fill['Buy'], fill['Shares'],
            canonical(Decimal(fill['Price'])), canonical(Decimal(fill['CommissionRub'])))


def signature(run):
    from stability import ledger
    fills = run['Fills'] or []
    book = ledger(run, {(int(f['strategyID']), f['Ticker']) for f in fills})
    ordered = list(map(normalized, fills))
    entries = [(ticker, minute) for ticker, minute, buy, *_ in ordered if buy]
    side = run['Formula']
    if len(set(entries)) != len(entries) or len(entries) != side['Entries']:
        raise ValueError('ambiguous entry')
    return dict(entries=entries, fills=sha(pack([ordered, book['residualShares'], side['NetRub'], side['ClosedNetRub']])),
                sessions=[run['From'], run['Through']], closed=side['Closed'], receipt=run['ReceiptSHA256'])


def group(rows):
    hits = defaultdict(list)
    groups = defaultdict(list)
    by = {}
    seen = set()
    for row in rows:
        ref = str(row['number']) + '-' + row['ticker']
        scores = row['scenarios']
        if set(scores) != set(TAGS) or ref in seen:
            raise ValueError('duplicate pair or missing scenario')
        seen.add(ref)
        digest = sha(pack({k: (v['sessions'], v['fills']) for k, v in scores.items()}))
        groups[digest].append(ref)
        for tag, sc in scores.items():
            for symbol, minute in sc['entries']:
                if symbol != row['ticker'] or ref in hits[tag, symbol, minute]:
                    raise ValueError('wrong instrument or duplicated entry')
                hits[tag, symbol, minute].append(ref)
    for tag in TAGS:
        events = [len(v) for (scenario, _, _), v in hits.items() if scenario == tag]
        by[tag] = dict(entries=sum(events), unique=len(events), repeated=sum(events)-len(events),
                       multipleRules=sum(x > 1 for x in events), maxOverlap=max(events, default=0))
    return dict(pairs=len(rows), signatures=len(groups),
                groups=[dict(hash=h, members=sorted(g)) for h, g in sorted(groups.items())], events=by), hits
