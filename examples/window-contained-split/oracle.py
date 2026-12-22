"""Independent synthetic signed integer window containment oracle."""
import re

LO, HI = -(1 << 63), (1 << 63)-1


def exact_int(v):
    return type(v) is int and LO <= v <= HI


def oracle(data):
    fields = ('train_start', 'train_end', 'holdout_start', 'holdout_end')
    assert set(data) == {'rows', *fields}
    ts, te, hs, he = (data[k] for k in fields)
    assert all(exact_int(v) for v in (ts, te, hs, he)) and ts < te <= hs < he
    assert isinstance(data['rows'], list) and len(data['rows']) <= 64
    seen, results = set(), []
    counts = dict(train_count=0, holdout_count=0, excluded_count=0)
    for r in data['rows']:
        assert set(r) == {'id', 'start', 'end'}
        key, a, b = (r[k] for k in ('id', 'start', 'end'))
        assert isinstance(key, str) and re.fullmatch('[A-Za-z0-9_.-]{1,64}', key) and key not in seen
        assert exact_int(a) and exact_int(b) and a < b
        seen.add(key)
        side = 'train' if ts <= a and b <= te else 'holdout' if hs <= a and b <= he else 'excluded'
        results.append(dict(r, disposition=side))
        counts[side+'_count'] += 1
    return dict(assignments=results, **counts)
