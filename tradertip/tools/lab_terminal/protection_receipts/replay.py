"""Compare r807 on complete bars and on matching, timely, normalized receipts only."""
from pathlib import Path
import gzip
import os
import sys
import subprocess

sys.path.insert(0, str(Path(__file__).resolve().parent))
from receipt_windows import analyze
from receipts import DOC, c, clock, encode, ensure, ns, publish, stamp


def compare(work):
    times, _, _, _ = analyze()
    expected = clock['readgz'](c.DOC / 'trace.json.gz')
    exe, tests = c.build(work)
    ensure(c.stage.digest(exe.read_bytes()) == expected['program'] and tests == expected['tests'], 'program')
    all_rows, batches = [], []
    original = iter(expected['points'])
    for method, scope, i, _, group in c.frames():
        baseline = [next(original) for _ in group]
        if scope != 'full':
            continue
        selected = [dict(r) for r in group if (i, ns(r['At'])) in times]
        if selected:
            selected[0]['New'] = True
        batches.append((method, i, group, baseline, selected))
        all_rows.extend(group + selected)
    ensure(next(original, None) is None and len(all_rows) == 2*(3931+len(times)), 'coverage')
    answers = c.run(exe, all_rows)
    ensure(c.run(exe, all_rows) == answers, 'unstable replay')
    stream = iter(answers)
    table, events, cut, reference = [], [], [], []
    for method, i, group, baseline, selected in batches:
        ensure([next(stream) for _ in group] == baseline, 'changed baseline')
        out = [next(stream) for _ in selected]
        n = (len(selected)+1)//2
        cut.extend(selected[:n])
        reference.extend(out[:n])
        def signals(seq, points):
            return [(r['At'], p['Current']) for r, p in zip(seq, points, strict=True) if p['Current']]
        full, found = signals(group, baseline), signals(selected, out)
        for t, kind in found:
            events.append(dict(method=method, index=i, candle=t, received=stamp(times[i, ns(t)]), signal=kind))
        table.append(dict(method=method, index=i, total=len(group), received=len(selected),
                          fullAt=full[0][0] if full else '', fullSignal=full[0][1] if full else '',
                          first=found[0][0] if found else '', signal=found[0][1] if found else '',
                          status='no_data' if not selected else 'observed', count=len(found)))
    ensure(next(stream, None) is None and c.run(exe, cut) == reference, 'future input changed earlier choices')
    print('Сборка и кэш, КиБ', subprocess.check_output(['du', '-sk', work], text=True).split()[0], flush=True)
    return {'signals.csv': clock['csv_bytes'](table), 'events.csv': clock['csv_bytes'](events),
            'points.json.gz': gzip.compress(encode(dict(program=expected['program'], tests=tests,
                                                         points=answers)), mtime=0)}


if __name__ == '__main__':
    ensure(sys.argv[1:] in ([], ['--save']), 'usage')
    root = Path(os.environ['TT_BUILD_DIR']).resolve()
    ensure(Path(os.environ['GOCACHE']).parent == root and root.parent.name.startswith('tt-build-'), 'private cache')
    for name, data in compare(root).items():
        publish(name, data, bool(sys.argv[1:]))
    print('Сверено с r807, включая повтор и усечённые ряды.')
