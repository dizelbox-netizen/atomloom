"""Assess the signal change if *every* timing opportunity returned its final archived bar."""
import os
from pathlib import Path
import subprocess
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
from estimate import DOC, PRIOR, estimate
from receipt_windows import analyze
from receipts import c, clock, ensure, ns, stamp


def replay(root):
    ready, _, _, _ = analyze()
    windows, _ = estimate()
    extra = {(r['index'], r['minute']) for r in windows if r['traded'] and r['reason'] == 'time_possible'}
    ensure(len(extra) == 357 and not extra.intersection((i, stamp(t)[:19]) for i, t in ready), 'overlap')
    pinned = clock['readgz'](PRIOR / 'points.json.gz')
    exe, tests = c.build(root)
    ensure(c.stage.digest(exe.read_bytes()) == pinned['program'] and tests == pinned['tests'], 'program')
    stream = iter(pinned['points'])
    batches, inputs = [], []
    for method, scope, i, _, group in c.frames():
        if scope != 'full':
            continue
        for _ in group:
            next(stream)
        received, augmented = [], []
        for row in group:
            key = (i, ns(row['At']))
            if key in ready:
                received.append(dict(row, New=not received))
            if key in ready or (i, stamp(key[1])[:19]) in extra:
                augmented.append(dict(row, New=not augmented))
        base = [next(stream) for _ in received]
        batches.append((method, i, received, augmented, base))
        inputs.extend(received + augmented)
    ensure(next(stream, None) is None and len(inputs) == 2*(2066*2+357), 'rows')
    result = c.run(exe, inputs)
    ensure(c.run(exe, inputs) == result, 'replay changed')
    out = iter(result)
    table, prefixes, checks = [], [], []
    for method, i, received, augmented, base in batches:
        ensure([next(out) for _ in received] == base, 'reference')
        after = [next(out) for _ in augmented]
        n = (len(after)+1)//2
        prefixes.extend(augmented[:n])
        checks.extend(after[:n])

        def signals(seq, points):
            return [(r['At'], p['Current']) for r, p in zip(seq, points, strict=True) if p['Current']]

        a, b = signals(received, base), signals(augmented, after)
        table.append(dict(method=method, index=i, received=len(received), added=len(augmented)-len(received),
                          before=len(a), after=len(b), new=len(set(b)-set(a)), disappeared=len(set(a)-set(b)),
                          firstBefore=a[0][0] if a else '', firstAfter=b[0][0] if b else '',
                          signal=b[0][1] if b else ''))
    ensure(next(out, None) is None and c.run(exe, prefixes) == checks, 'prefix changed')
    print('Наблюдений', len(inputs), 'КиБ', subprocess.check_output(['du', '-sk', root], text=True).split()[0])
    return clock['csv_bytes'](table)


if __name__ == '__main__':
    ensure(sys.argv[1:] in ([], ['--save']), 'usage')
    root = Path(os.environ['TT_BUILD_DIR']).resolve()
    ensure(root.parent.name.startswith('tt-build-') and Path(os.environ['GOCACHE']).parent == root, 'private cache')
    data = replay(root)
    target = DOC / 'signals.csv'
    if sys.argv[1:]:
        with target.open('xb') as f:
            f.write(data)
    else:
        ensure(data == target.read_bytes(), 'signals changed')
