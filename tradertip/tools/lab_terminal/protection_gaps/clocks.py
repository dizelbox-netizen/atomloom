"""Link anonymous stage clocks back to chained events and parameter observations."""
import gzip
import json
import re
import sys
from collections import Counter
from hashlib import sha256
from pathlib import Path

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent/'protection_sessions'))
from windows import book, START, CUT, RELEASE, DOC as PRIOR, ensure, at
from schedule import ns
import events

DOC = PRIOR.parent/'protection-gaps-2026-12-21'
SEC = 10**9


def profiles(stream):
    previous = ''
    for number, line in enumerate(stream, 1):
        ensure(line.endswith(b'\n'), 'incomplete profile')
        row = json.loads(line)
        digest = row['digest']
        ensure(re.fullmatch('[a-f0-9]{64}', digest), 'invalid fingerprint')
        mark = b'"digest":"' + digest.encode() + b'"'
        ensure(row['sequence'] == number and row['previous'] == previous, 'broken history')
        ensure(line.count(mark) == 1 and
               sha256(line.strip().replace(mark, b'"digest":""')).hexdigest() == digest, 'damaged profile')
        previous = digest
        yield row


def account(r, p):
    e = r['Envelope']
    i = e['Input']
    raw = p['cycleObservation']
    ensure(r['CodeID'] == e['CodeID'] and (r['Session'], r['Cycle'], e['CodeID'], e['Digest']) ==
           (p['session'], p['cycle'], p['codeID'], p['decisionDigest']), 'binding')
    issue = p.get('issue', '')
    ensure(issue in ('', 'parameter_capture_unavailable'), 'unknown issue')
    ensure(sha256(raw.encode()).hexdigest() == i['CycleInputsID'], 'observation hash')
    if issue == 'parameter_capture_unavailable':
        ensure(not p['profile'] and not p['profileID'], 'inconsistent missing profile')
    else:
        ensure(sha256(p['profile'].encode()).hexdigest() == p['profileID'], 'profile hash')
    d = json.loads(raw)
    ensure(not any(x.get('Issue') for x in (d, d['Account'])), 'reported issue')
    a = d['Account']
    snap = a['Snapshot']
    begin, got, end, decision, risk, consumed = map(ns, (
        a['StartedAt'], snap['retrievedAt'], a['CompletedAt'], d['DecisionAt'],
        d['RiskReceivedAt'], d['ConsumedAt']))
    ensure(ns(r['At']) == ns(p['at']) == ns(i['At']) == decision, 'different decision clocks')
    ensure(begin <= end <= decision <= risk <= consumed and got <= end, 'out of order')
    return a, dict(read=begin, snapshot=got, ready=end, decision=decision, risk=risk,
                   consumed=consumed, persisted=d.get('CheckpointStatus') == 'PERSISTED', issue=issue)


def held(r, a, position):
    symbol, qty = position['ticker'], position['qty']
    snap = a['Snapshot']
    sizes = [x['qty'] for x in snap.get('positions') or [] if x['ticker'] == symbol]
    i = r['Envelope']['Input']
    ensure(sizes == [qty] and a['Ledger'][symbol]['Quantity'] == qty and
           i['State']['Positions'][symbol] == qty, 'position mismatch')
    quotes = [q['Fields'] for q in i['Quotes'] or [] if q['Fields']['Ticker'] == symbol]
    ensure(len(quotes) <= 1, 'duplicate quote')
    q = quotes[0] if quotes else {}
    return dict(index=position['index'], quote=bool(q), markTime=bool(q.get('PositionPriceTime')),
                quoteOk=not q.get('Error') and (q.get('Price') or 0) > 0,
                brokerMark=(snap.get('marketPricesRub') or {}).get(symbol, 0) > 0)


def check_partial(r, p, trades):
    # These two events have no envelope. Match the clocks and the separately
    # chained snapshot, but never promote either to a verified decision.
    t = ns(r['At'])
    ensure(p.get('issue') == 'decision_capture_unavailable' and not p.get('decisionDigest')
           and not r.get('Envelope') and (p['session'], p['cycle'], p['codeID'], ns(p['at'])) ==
           (r['Session'], r['Cycle'], r['CodeID'], t), 'unmatched capture error')
    position, = [x for x in trades if ns(x['begin']) <= t <= ns(x['end'])]
    d = json.loads(p['cycleObservation'])
    a = d['Account']
    qty, ticker = position['qty'], position['ticker']
    ensure(not d.get('Issue') and not a.get('Issue') and a['Ledger'][ticker]['Quantity'] == qty and
           [x['qty'] for x in a['Snapshot']['positions'] if x['ticker'] == ticker] == [qty]
           and ns(a['StartedAt']) <= ns(a['Snapshot']['retrievedAt']) <= ns(a['CompletedAt']) <= t
           and t == ns(d['DecisionAt']) <= ns(d['RiskReceivedAt']) <= ns(d['ConsumedAt']),
           'uncorroborated partial observation')


def run_root(f):
    return next(d.parent for d in f.parents if d.name == 'decisions')


def journal(f, size, trades, counts):
    path = f.with_name('parameter-profiles.jsonl')
    ensure(path.resolve() == path and path.is_file(), 'redirected profile')
    records = events.read_frames(f, size)
    _, first = next(records)
    if ns(first['At']) > ns(CUT):
        return
    counts['files'] += 1
    current = {}
    previous = ns(first['At'])
    yield previous, 'session_start', None
    with path.open('rb') as src:
        params = profiles(src)
        for t, r in records:
            when = ns(r['At'])
            if when > ns(CUT):
                break
            stage = r['Stage']
            if r.get('RecordingGap'):
                gap = r['RecordingGap']
                ensure(not any(at(gap['FirstAt']) <= p['end'] and at(gap['LastAt']) >= p['begin']
                               for p in trades), 'recording gap during holding')
                counts['outsideGaps'] += 1
            key = r['Cycle']
            if stage == 'session_end':
                yield when, stage, None
            if stage == 'capture_error':
                ensure(key not in current, 'duplicate partial trace')
                check_partial(r, next(params), trades)
                current[key] = dict(decision=when, issue='decision_capture_unavailable')
                counts['captureErrors'] += 1
                yield when, stage, current[key]
            if stage == 'decision':
                ensure(key not in current, 'duplicate decision')
                a, cycle = account(r, next(params))
                counts['profiles'] += 1
                if when < previous:
                    counts['retroactive'] += 1
                for pos in trades:
                    if pos['begin'] <= t <= pos['end']:
                        cycle.update(held(r, a, pos))
                current[key] = cycle
                yield when, stage, cycle
            if stage in ('after_rebalance', 'execution_candidates', 'cycle_end'):
                ensure(key in current, 'stage without decision')
                cycle = current[key]
                if stage == 'execution_candidates' and cycle['issue'] == 'decision_capture_unavailable':
                    ensure(not r.get('Actions'), 'partial cycle with candidates')
                ensure(stage not in cycle, 'duplicate stage')
                cycle[stage] = when
                if stage == 'cycle_end':
                    del current[key]
            if stage == 'execution_outcome' and r.get('Outcome') in ('placement_attempt', 'placement_returned_success'):
                ensure(key in current and current[key]['issue'] != 'decision_capture_unavailable',
                       'unbound placement')
                cycle = current[key]
                for act in r['Actions']:
                    if not act['IsBuy'] and not act['Short'] and not act.get('Cover') and cycle.get('index'):
                        ensure(act['Ticker'] == trades[cycle['index']-1]['ticker'], 'sale ticker')
                        cycle.setdefault('order', []).append([r['Outcome'], when])
            previous = when
        else:
            for p in params:
                if any(x['begin'] <= at(p['at']) <= x['end'] for x in trades):
                    counts['unmatched'] += 1
                    yield ns(p['at']), 'unmatched', None
                else:
                    counts['outsideUnmatched'] += 1
        counts['unfinished'] += len(current)


def collect():
    trades = book()
    inv = events.inventory(RELEASE, START)
    counts = Counter()
    cycles, boundaries = [], []
    for f, signature in sorted(inv.items()):
        root = run_root(f)
        for t, stage, c in journal(f, signature[-1], trades, counts):
            if c is None:
                boundaries.append((root, t, stage))
            else:
                cycles.append((c['decision'], root, f, c))
    after = events.inventory(RELEASE, START)
    ensure(inv.keys() == after.keys() and
           all(after[f][:2] == v[:2] and after[f][2] >= v[2] for f,v in inv.items()),
           'journal changed')
    return sorted(cycles), boundaries, counts


def check(cycles):
    base = json.loads(gzip.decompress((PRIOR/'cycles.json.gz').read_bytes()))
    for p in base:
        matches = [c for _, _, _, c in cycles if c.get('index') == p['index']]
        ensure(len(matches) == len(p['intervals']), 'cycle count')
        orders = []
        for c, expected in zip(matches, p['intervals'], strict=True):
            steps = ('decision','after_rebalance','execution_candidates')
            ensure([c[s]//1000 for s in steps] == [ns(t)//1000 for t in expected], 'stage timestamps')
            ensure(c['consumed'] <= c['after_rebalance'] <= c['execution_candidates'] <= c['cycle_end'], 'clocks')
            orders.extend(c.get('order', []))
        ensure([o[0] for o in orders] == ['placement_attempt', 'placement_returned_success'] and
               [o[1]//1000 for o in orders] == [ns(t)//1000 for t in p['sending']], 'sending timestamps')


def data():
    cycles, bounds, counts = collect()
    check(cycles)
    result = []
    for pos in book():
        items = []
        for when, root, file, c in cycles:
            if ns(pos['begin']) <= when <= ns(pos['end']):
                ensure(c.get('index') == pos['index'] or c['issue'] == 'decision_capture_unavailable',
                       'unrecognized position')
                items.append((root, file, c))
        clocks = []
        previous = None
        for root, file, c in items:
            relation = 'initial' if previous is None else (
                'same' if previous[1] == file else 'rotation' if previous[0] == root else 'different_run')
            clocks.append(dict(c, relation=relation))
            previous = root, file
        marks = sorted([t, tag] for root, t, tag in bounds if ns(pos['begin']) <= t <= ns(pos['end']))
        result.append(dict(index=pos['index'], cycles=clocks, marks=marks))
    return dict(counts=counts, positions=result)


if __name__ == '__main__':
    report = data()
    print(report['counts'])
    all_rows = [c for p in report['positions'] for c in p['cycles']]
    print(Counter(k for c in all_rows for k,v in c.items() if v is True))
    print(Counter(c['relation'] for c in all_rows))
    raw = gzip.compress(json.dumps(report, separators=(',', ':'), sort_keys=True).encode(), mtime=0)
    path = DOC/'clocks.json.gz'
    if sys.argv[1:] == ['--save']:
        with path.open('xb') as f:
            f.write(raw)
    else:
        ensure(not sys.argv[1:] and raw == path.read_bytes(), 'clock capture differs')
