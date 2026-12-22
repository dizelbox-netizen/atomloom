"""Match receipt intervals to position, cycle and schedule, then select at most one per minute."""
from collections import Counter, defaultdict
import csv
import gzip
from pathlib import Path
import sys

sys.path.insert(0, str(Path(__file__).resolve().parent))
from receipts import BUDGET, CAL, D, DOC, MIN, SUMMARY, c, clock, encode, ensure, ns, publish, stamp


def eligible(close, until, sent, got, cycles, segments):
    ensure(close <= sent <= got and until <= close + MIN, 'response chronology')
    matches = [(lo, hi) for lo, hi in cycles if lo <= sent <= got <= hi]
    if not matches:
        return 'unlinked'
    ensure(len(matches) == 1, 'ambiguous cycle')
    if got >= until:
        return 'late'
    if got - sent >= BUDGET:
        return 'timeout'
    end = matches[0][1]
    for s in segments:
        if s['State'] == 'eligible' and max(got, s['From']) <= min(end, s['To']-1, until-1):
            return 'possible'
    return 'calendar'


def classify(entries, reference):
    valid, states = [], []
    for sent, got, status, price, outcome in sorted(entries):
        if status == 'NORMALIZED':
            ensure(price and tuple(D(n) for n in price) == reference, 'different candle')
            if outcome == 'possible':
                valid.append((sent, got))
            states.append(outcome)
        else:
            ensure(price is None, 'unexpected price')
            states.append(status.lower())
    if valid:
        return 'received', valid[0]
    if 'calendar' in states:
        return 'calendar', None
    if not states:
        return 'no_request', None
    return states[0], None


def analyze():
    raw = clock['readgz'](DOC / 'receipts.json.gz')
    traces = clock['readgz'](SUMMARY)['positions']
    cycles = {r['index']: [(s['after_rebalance'], s['execution_candidates']) for s in r['cycles']
                           if s['issue'] != 'decision_capture_unavailable']
              for r in traces}
    ensure(cycles == {r['index']: [(ns(a), ns(b)) for _, a, b in r['intervals']]
                      for r in clock['readgz'](CAL / 'cycles.json.gz')}, 'inconsistent clocks')
    ensure(len(cycles) == 20 and sum(map(len, cycles.values())) == 5434, 'cycles')
    with gzip.open(CAL / 'minutes.csv.gz', 'rt') as f:
        rows = list(csv.DictReader(f))
    segments = clock['readgz'](CAL / 'decisions.json.gz')
    idx = {(int(r['index']), ns(r['end'])): (r, sg) for r, sg in zip(rows, segments, strict=True)}
    ensure(len(idx) == 5805, 'intervals')
    trades, bars, _ = c.inputs()
    archive = {(i, ns(t)): (D(hi), D(px), D(qty)) for i, seq in enumerate(bars, 1) for t, hi, px, qty in seq}
    ensure(len(archive) == 3931 and set(archive) == {k for k, (r, _) in idx.items() if int(r['traded'])}, 'bars')
    by_minute = defaultdict(list)
    attempts = Counter()
    for i, t, a, b, status, value in raw['receipts']:
        row, timetable = idx[i, t]
        outcome = eligible(t, ns(row['until']), a, b, cycles[i], timetable)
        attempts[status, outcome, (i, t) in archive] += 1
        by_minute[i, t].append((a, b, status, value, outcome))
    observed, results, matrix = {}, [], []
    for i, trade in enumerate(trades, 1):
        counts = Counter()
        for (j, t), price in archive.items():
            if j != i:
                continue
            row, _ = idx[i, t]
            group = by_minute.get((i, t), [])
            state, times = classify(group, price)
            counts[state] += 1
            if times:
                ensure(int(row['eligibleCycle']), 'missing intersection')
                observed[i, t] = times[1]
            matrix.append(dict(index=i, ticker=trade['ticker'], closed=stamp(t)[:19],
                               overlap=int(row['eligibleCycle']), state=state, requests=len(group),
                               firstRequestMs=(min(v[0] for v in group)-t)//1_000_000 if group else '',
                               receivedMs=(times[1]-t)//1_000_000 if times else ''))
        ensure(set(counts) <= {'received', 'calendar', 'empty', 'no_request'}, 'review additional reasons')
        results.append(dict(index=i, ticker=trade['ticker'], opened=trade['opened'], net=trade['net'],
                            traded=sum(counts.values()), received=counts['received'], empty=counts['empty'],
                            noRequest=counts['no_request'], calendar=counts['calendar']))
    ensure(len(matrix) == 3931 and len(observed) == sum(r['received'] for r in results), 'totals')
    summary = dict(frames=sum(d['frames'] for d in raw['days']), m1=sum(d['m1'] for d in raw['days']),
                   linked=len(raw['receipts']), minutes=len(by_minute),
                   stages=[[*key, n] for key, n in sorted(attempts.items())],
                   afterEmpty=sum(any(v[2] == 'EMPTY' and v[1] < when for v in by_minute[key])
                                  for key, when in observed.items()),
                   totals={key: sum(r[key] for r in results)
                           for key in ('traded', 'received', 'empty', 'noRequest', 'calendar')})
    return observed, results, matrix, summary


if __name__ == '__main__':
    ensure(sys.argv[1:] in ([], ['--save']), 'usage')
    _, results, matrix, summary = analyze()
    print(summary)
    for label, body in [('windows.json', encode(summary)), ('positions.csv', clock['csv_bytes'](results)),
                        ('minutes.csv.gz', gzip.compress(clock['csv_bytes'](matrix), mtime=0))]:
        publish(label, body, bool(sys.argv[1:]))
