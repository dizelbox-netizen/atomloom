"""Intersect half-open calendar windows and independently recorded stage boundaries."""
from collections import Counter
from io import StringIO
from pathlib import Path
import csv
import gzip
import json
import sys

sys.path.insert(0, str(Path(__file__).resolve().parent))
from clocks import SEC, DOC, ensure, ns, book
from runtime import windows

STEPS = ('beforeFirst', 'between', 'acrossRuns', 'rotation', 'reading', 'preDecision',
         'calculation', 'incompleteTrace', 'tail', 'submission', 'afterLast')


def spans(position, clocks):
    left = ns(position['begin'])
    for c in clocks:
        if c.get('index'):
            begin = c['read']
            ensure(begin <= c['snapshot'] <= c['ready'] <= c['decision'] <= c['risk'] <=
                   c['consumed'] <= c['after_rebalance'], 'bad account clocks')
        else:
            ensure(c['issue'] == 'decision_capture_unavailable', 'unexpected missing decision')
            begin = c['decision']
        relation = dict(initial='beforeFirst', same='between', different_run='acrossRuns',
                        rotation='rotation')[c['relation']]
        yield left, begin, relation
        if c.get('index'):
            yield begin, c['ready'], 'reading'
            yield c['ready'], c['decision'], 'preDecision'
            yield c['decision'], c['after_rebalance'], 'calculation'
            yield c['after_rebalance'], c['execution_candidates'], 'recorded'
        else:
            yield begin, c['cycle_end'], 'incompleteTrace'
            left = c['cycle_end']
            continue
        start = c['execution_candidates']
        if c.get('order'):
            (_, attempt), (_, response) = c['order']
            yield start, attempt, 'tail'
            yield attempt, response, 'submission'
            start = response
        yield start, c['cycle_end'], 'tail'
        left = c['cycle_end']
    if left < ns(position['end']):
        yield left, ns(position['end']), 'afterLast'


def intersect(parts, lo, hi):
    times = Counter()
    for a,b,label in parts:
        ensure(a <= b, 'overlapping cycle times')
        times[label] += max(0, min(b,hi)-max(a,lo))
    ensure(sum(times.values()) == hi-lo and not times['recorded'], 'window not uniquely explained')
    return times


def classify(times, records):
    if times['submission']:
        return 'submission'
    if records['lotMismatch']:
        ensure(times['incompleteTrace'], 'no identified partial cycle')
        return 'capture_error'
    if records['accountDeadline'] or records['accountInternal']:
        return 'account_error'
    if records['shutdown'] or records['launch']:
        return 'restart'
    if times['acrossRuns']:
        return 'between_runs'
    if times['rotation']:
        return 'rotation'
    if times['beforeFirst']:
        return 'before_first'
    if times['between'] == sum(times.values()):
        return 'between_only'
    if not times['between']:
        return 'within_cycle'
    return 'mixed'


def analyze(doc, live, gaps):
    result = []
    positions = book()
    for g, report in zip(gaps, live, strict=True):
        i = g['index']-1
        p = doc['positions'][i]
        lo,hi = g['start'],g['stop']
        ensure(p['index'] == positions[i]['index'] == g['index'] and report['candle'] == g['candle'],
               'position or runtime changed')
        parts = list(spans(positions[i],p['cycles']))
        times = intersect(parts,lo,hi)
        ensure(bool(times['submission']) == bool(g['sending']), 'order evidence')
        captures = [c for c in p['cycles'] if not c.get('index') and lo <= c['decision'] < hi]
        for c in captures:
            ensure(c['decision'] <= c['after_rebalance'] <= c['execution_candidates'] <= c['cycle_end'] <= hi
                   and any(k=='lotMismatch' and t+SEC > c['decision'] and t <= c['after_rebalance']
                           for t,k in report['facts']), 'error outside partial cycle')
        r = Counter(report['records'])
        ensure(len(captures) == r['lotMismatch'] and not r['accountOther'] and not r['auditOther'], 'unclassified error')
        marks = Counter(k for t,k in p['marks'] if lo <= t < hi)
        ensure(not marks['unmatched'], 'unmatched profile in eligible window')
        result.append(dict(index=g['index'], ticker=g['ticker'], loss=g['loss'], candle=g['candle'],
                           group=classify(times,r), logLines=sum(r.values()), runtimeSources=report['sources'],
                           accountInternal=r['accountInternal'], accountDeadline=r['accountDeadline'],
                           lotMismatch=r['lotMismatch'], started=marks['session_start'], ended=marks['session_end'],
                           eligibleNs=hi-lo, **{s+'Ns':times[s] for s in STEPS}))
    return result


def summarize(rows):
    c = Counter(r['group'] for r in rows)
    totals = {s:sum(r[s+'Ns'] for r in rows) for s in STEPS}
    ensure(sum(totals.values()) == sum(r['eligibleNs'] for r in rows), 'total duration mismatch')
    return dict(windows=len(rows), groups=c, logWindows=sum(bool(r['logLines']) for r in rows),
                internal=sum(r['accountInternal'] for r in rows), deadline=sum(r['accountDeadline'] for r in rows),
                ns=totals, overlaps={s:sum(r[s+'Ns'] > 0 for r in rows) for s in STEPS})


def calculate():
    doc = json.loads(gzip.decompress((DOC/'clocks.json.gz').read_bytes()))
    runtime = json.loads((DOC/'runtime.json').read_bytes())
    rows = analyze(doc, runtime, windows())
    result = {name:summarize([r for r in rows if select(r)]) for name,select in (
        ('all', lambda r: True), ('loss', lambda r: r['loss']), ('win', lambda r: not r['loss']),
        ('magn2', lambda r: r['index'] == 2), ('lossAfter', lambda r: r['loss'] and r['index'] >= 13))}
    return rows, result


if __name__ == '__main__':
    rows, totals = calculate()
    f = StringIO()
    w = csv.DictWriter(f, fieldnames=list(rows[0]), lineterminator='\n')
    w.writeheader()
    w.writerows(rows)
    for name, content in (('gaps.csv',f.getvalue()),('summary.json',json.dumps(totals,sort_keys=True,indent=2)+'\n')):
        path = DOC/name
        if sys.argv[1:] == ['--save']:
            with path.open('xb') as output:
                output.write(content.encode())
        else:
            ensure(not sys.argv[1:] and content.encode() == path.read_bytes(), 'different report')
    for name in totals:
        print(name,totals[name]['windows'],totals[name]['groups'])
