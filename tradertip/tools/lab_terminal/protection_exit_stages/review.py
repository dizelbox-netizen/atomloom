"""Account for losses by the first missing step or the realized effect of an exit."""
from collections import Counter, defaultdict
import csv
from decimal import Decimal as D
import gzip
import io
from pathlib import Path
import sys

EV = Path(__file__).resolve().parents[3] / 'docs/ui-audit/evidence'
BASE = EV / 'protection-fixed-2026-12-21'
DOC = EV / 'protection-exit-stages-2026-12-21'
KEY = ('period', 'delay', 'cost', 'mode')
STAGES = ('noSample', 'noSignal', 'noAttempt', 'notFilled', 'better', 'unchanged', 'worse')
MISSES = ('volume', 'price', 'both', 'no_print', 'conflict')


def require(condition, message):
    if not condition:
        raise ValueError(message)


def key(row):
    return tuple(row[k] for k in KEY)


def classify(row):
    samples, signals, attempts, filled = (int(row[k]) for k in ('observations', 'signals', 'attempts', 'filled'))
    before, after, change = (D(row[k]) for k in ('originalNet', 'afterNet', 'difference'))
    require(samples >= signals >= attempts >= filled >= 0 and filled in (0, 1), 'invalid stages')
    require(sum(int(row[k]) for k in MISSES) == attempts - filled, 'lost order')
    require(bool(row['earlyClose']) == bool(row['sent']) == bool(filled), 'lost fill')
    require(after - before == change and (filled or not change), 'unexplained cash change')
    if not samples:
        return 'noSample'
    if not signals:
        return 'noSignal'
    if not attempts:
        return 'noAttempt'
    if not filled:
        return 'notFilled'
    return 'better' if change > 0 else 'worse' if change < 0 else 'unchanged'


def summarize(group, records, ref):
    rows = [(r, classify(r)) for r in records]
    total = sum(D(r['difference']) for r in records)
    require(total == D(ref['changeRub']), 'account total')
    require(sum(D(r['originalNet']) < 0 for r in records) == int(ref['originalNegative']), 'negative count')
    opened = [r for r in records if int(r['remaining']) > 0]
    closed = [(r, s) for r, s in rows if not int(r['remaining'])]
    require(all(r['originalClose'] for r, _ in closed), 'missing close')
    losses = [(r, s) for r, s in closed if D(r['originalNet']) < 0]
    nonloss = [r for r, _ in closed if D(r['originalNet']) >= 0]
    counts = Counter(s for _, s in losses)
    failed = [r for r, s in losses if s == 'notFilled']
    fails = Counter()
    for r in failed:
        for k in MISSES:
            fails[k] += int(r[k])
    require(sum(fails.values()) == sum(int(r['attempts']) for r in failed), 'missed orders')
    reduced = sum(D(r['difference']) for r, s in losses if s == 'better')
    deeper = -sum(D(r['difference']) for r, s in losses if s == 'worse')
    winners = sum(D(r['difference']) for r in nonloss)
    open_effect = sum(D(r['difference']) for r in opened)
    require(reduced - deeper + winners + open_effect == total, 'incorrect partition')
    original_loss = -sum(D(r['originalNet']) for r, _ in losses)
    missed_loss = -sum(D(r['originalNet']) for r, s in losses if s in STAGES[:4])
    require(sum(counts.values()) == len(losses) and original_loss > 0, 'loss scope')
    return dict(zip(KEY, group), purchases=len(records), unclosed=len(opened), losses=len(losses),
                **{k: counts[k] for k in STAGES},
                noLongerNegative=sum(D(r['afterNet']) >= 0 for r, _ in losses),
                newlyNegative=sum(D(r['afterNet']) < 0 for r in nonloss),
                missedOrders=sum(fails.values()), **{k+'Orders': fails[k] for k in MISSES},
                lossRub=original_loss, noSaleLossRub=missed_loss,
                improvedRub=reduced, worsenedRub=deeper, netOnLossRub=reduced-deeper,
                netOnOtherClosedRub=winners, openChangeRub=open_effect, totalChangeRub=total)


def review():
    groups = defaultdict(list)
    controls = defaultdict(dict)
    with gzip.open(BASE/'positions.csv.gz', 'rt') as stream:
        for row in csv.DictReader(stream):
            k = key(row)
            groups[k].append(row)
            purchase = tuple(row[f] for f in ('ticker', 'strategy', 'opened', 'shares', 'entryPrice'))
            require(purchase not in controls[k], 'duplicate purchase')
            controls[k][purchase] = tuple(row[f] for f in ('originalClose', 'remaining', 'originalNet', 'originalParts'))
    with (BASE/'cash.csv').open() as stream:
        ref = {key(row): row for row in csv.DictReader(stream)}
    require(len(groups) == 16 and groups.keys() == ref.keys(), 'scenario scope')
    for k, rows in controls.items():
        require(k[-1] in ('weak', 'persistent') and rows == controls[k[:-1]+('weak',)], 'changed purchases')
    require(sum(len(v) for k, v in groups.items() if k[-1] == 'weak') == 3216, 'purchase count')
    result = [summarize(k, rows, ref[k]) for k, rows in sorted(groups.items())]
    out = io.StringIO()
    writer = csv.DictWriter(out, list(result[0]), lineterminator='\n')
    writer.writeheader()
    writer.writerows(result)
    return out.getvalue().encode()


if __name__ == '__main__':
    data = review()
    target = DOC/'stages.csv'
    if sys.argv[1:] == ['--save']:
        with target.open('xb') as f:
            f.write(data)
    elif sys.argv[1:] or data != target.read_bytes():
        raise ValueError('unexpected result')
    print('Сверены этапы защиты на 3 216 покупках в восьми сценариях для двух правил.')
