"""Read only timestamped, allowlisted categories from sandbox runtime logs."""
from collections import Counter
from datetime import datetime
from pathlib import Path
import csv
import gzip
import json
import re
import sys

sys.path.insert(0, str(Path(__file__).resolve().parent))
from clocks import START, CUT, RELEASE, SEC, PRIOR, DOC, at, ns, ensure, events, run_root

ANSI = re.compile(r'\x1b\[[0-9;]*m')
STAMP = re.compile(r'^(\d\d:\d\d:\d\d) (.*)$')


def windows():
    with gzip.open(PRIOR/'minutes.csv.gz', 'rt') as f:
        bars = list(csv.DictReader(f))
    segments = json.loads(gzip.decompress((PRIOR/'decisions.json.gz').read_bytes()))
    selected = []
    for row, pieces in zip(bars, segments, strict=True):
        if row['assessment'] != 'no_cycle':
            continue
        allowed = [x for x in pieces if x['State'] == 'eligible']
        ensure(allowed and all(a['To'] == b['From'] for a,b in zip(allowed, allowed[1:])), 'split eligibility')
        lo, hi = allowed[0]['From'], allowed[-1]['To']
        ensure(ns(row['end']) <= lo < hi <= ns(row['until']) and hi-lo == int(row['eligibleNs'])
               and row['cycleOverlap'] == '0' and row['traded'] == '1', 'calendar window')
        selected.append(dict(index=int(row['index']), ticker=row['ticker'], loss=int(row['loss']),
                             candle=row['end'], start=lo, stop=hi, sending=int(row['duringSubmission'])))
    ensure(len(selected) == 173 and all(x['stop'] <= y['start'] for x,y in zip(selected, selected[1:])),
           'unexpected sample')
    return selected


def category(line):
    if line.startswith('[engine] состояние счёта не подтверждено:'):
        if 'rpc error: code = Internal' in line:
            return 'accountInternal'
        if 'deadline exceeded' in line.lower() or 'DeadlineExceeded' in line:
            return 'accountDeadline'
        return 'accountOther'
    if line.startswith('[decision-audit]') and 'неполное свидетельство решения' in line:
        return 'lotMismatch' if 'instrument lot differs from observed decision input' in line else 'auditOther'
    if line.startswith('[engine] автоторговля запущена'):
        return 'launch'
    if line.startswith('[engine] остановка'):
        return 'shutdown'
    if line.startswith(('[ai2-py]', '[ai2]', '[ai2-sandbox]')):
        return 'ai2'
    if line.startswith(('[minute-history]', '[lab-history]')):
        return 'history'
    return 'other'


def seconds(stream, start):
    last = None
    day = start.date()
    midnight = ns(datetime.combine(day, datetime.min.time(), tzinfo=START.tzinfo))
    for line in stream:
        m = STAMP.match(ANSI.sub('', line))
        if not m:
            continue
        current = m[1]
        if last and current < last:
            ensure(last[:2] >= '21' and current[:2] < '03', 'invalid rollover')
            midnight += 86400*SEC
        h, minute, second = map(int, current.split(':'))
        ensure(h < 24 and minute < 60 and second < 60, 'invalid log clock')
        t = midnight + (h*3600 + minute*60 + second)*SEC
        if last is None:
            if t < ns(start) - SEC and start.hour == 23 and h == 0:
                midnight += 86400*SEC
                t += 86400*SEC
            ensure(ns(start)-SEC < t <= ns(start)+21*SEC, 'first timestamp inconsistent')
        last = current
        yield t, m[2]
    ensure(last, 'empty log')


def evidence():
    gaps = windows()
    counts = [Counter() for g in gaps]
    roots = [set() for g in gaps]
    facts = [[] for g in gaps]
    sources = set()
    for path in RELEASE.glob('session-*/runtime.log'):
        if path.stat().st_mtime < START.timestamp():
            continue
        startfile = path.parent/'started.json'
        ensure(path.resolve() == path and startfile.resolve() == startfile, 'redirected runtime')
        start = at(json.loads(startfile.read_bytes())['at'])
        if start > CUT:
            continue
        sources.add(path.parent)
        i = 0
        with path.open(errors='replace') as f:
            for t, text in seconds(f, start):
                while i < len(gaps) and t >= gaps[i]['stop']:
                    i += 1
                if i == len(gaps):
                    break
                if gaps[i]['start'] <= t and t+SEC <= gaps[i]['stop']:
                    label = category(text)
                    roots[i].add(path.parent)
                    counts[i][label] += 1
                    if label not in ('other', 'ai2', 'history'):
                        facts[i].append([t, label])
        for i, g in enumerate(gaps):
            if g['start'] <= ns(start) < g['stop']:
                facts[i].append([ns(start), 'newRun'])
    for f, sig in events.inventory(RELEASE, START).items():
        if f.stat().st_mtime < START.timestamp():
            continue
        first, _ = next(events.read_frames(f, sig[-1]))
        if first <= CUT:
            ensure(run_root(f) in sources, 'no runtime for decision session')
    return [dict(candle=g['candle'], sources=len(rs), records=c, facts=sorted(m))
            for g,rs,c,m in zip(gaps,roots,counts,facts,strict=True)]


if __name__ == '__main__':
    result = evidence()
    raw = (json.dumps(result, sort_keys=True, separators=(',', ':'))+'\n').encode()
    path = DOC/'runtime.json'
    if sys.argv[1:] == ['--save']:
        with path.open('xb') as f:
            f.write(raw)
    else:
        ensure(not sys.argv[1:] and raw == path.read_bytes(), 'different runtime summary')
    print(sum((Counter(x['records']) for x in result), Counter()))
