"""Verify the saved scenario partitions independently of the historical programs."""
from pathlib import Path
from decimal import Decimal as D
from itertools import product
from hashlib import sha256
import json
import csv

HERE = Path(__file__).resolve().parents[3]/'docs/ui-audit/evidence/protection-retries-2026-12-21'


def table(name):
    with (HERE/(name+'.csv')).open() as f:
        return list(csv.DictReader(f))


def key(r):
    return r['period'],int(r['delay']),r['cost']


def check():
    if not __debug__:
        raise ValueError('checking disabled')
    data = json.loads((HERE/'native.json').read_bytes())
    assert data['protocol']==sha256((HERE/'PROTOCOL.md').read_bytes()).hexdigest()
    assert not any(data[k] for k in ['network','installed','validatedOOS','executionAuthorized'])
    assert len(set(data['programs'].values()))==3 and len(set(data['receipts'].values()))==6
    for k,digest in dict(early='19f8d50954f1a3b8ef45376b3dc540bdfdec85fa32fa1fa91ede5db6c6445057',
                         late='650bccce8bac183d0017b3827b7a104c0355b701c08d537a2ffdf33a2d7c5bb7').items():
        assert data['receipts']['baseline_'+k]==digest
    grid = set(product(('early','late'),(2,5),('base','double-cost-delay')))
    modes = ('baseline','first_only','miss_first')
    accounts = {(key(r),r['mode']):r for r in data['rows']}
    assert set(accounts)==set(product(grid,modes)) and len(data['rows'])==24
    for (_,m),r in accounts.items():
        assert D(r['totalRub'])==D(r['otherRub'])+D(r['closedRub'])
        assert D(r['closedRub'])==D(r['winningNetRub'])+D(r['losingNetRub'])
        assert r['wins']+r['losses']<=r['closed'] and r['closed']+int(r['residualShares']>0)==r['purchases']
        assert r['eligible']<=r['purchases'] and r['retryFills']<=r['retryPositions']<=r['firstExpired']
        assert r['firstExpired']==sum(r['expiration'].values())
        assert r['firstFilled']+r['firstExpired']==r['attemptedPositions']
        assert r['attemptedPositions']+r['attemptsAfterFirst']==r['attempts']
        assert r['volume']['sharedMinutes']==0 and r['volume']['maxOrders']==1
        if m=='first_only':
            assert r['attemptsAfterFirst']==0
        elif m=='miss_first':
            assert r['skipped']==r['eligible']
    entries = table('entries')
    assert {(key(r),r['mode']) for r in entries}==set(product(grid,modes[1:])) and len(entries)==16
    for x in entries:
        baseline, cur = accounts[key(x),'baseline'], accounts[key(x),x['mode']]
        assert int(x['paired'])+int(x['removed'])==baseline['closed']
        assert int(x['paired'])+int(x['added'])==cur['closed']
        assert int(x['paired'])==sum(int(x[k]) for k in ('better','worse','same'))
        assert D(x['totalRub'])==D(cur['totalRub'])-D(baseline['totalRub'])
        assert D(x['mixRub'])==D(x['addedRub'])+D(x['removedRub'])
        difference = sum(D(x[k]) for k in ('saleRub','sizeRub','mixRub','otherRub'))
        assert abs(difference-D(x['totalRub']))<=D('1e-12')
    fixed, groups = table('fixed'), table('groups')
    assert len(fixed)==16 and len(groups)==48 and {key(r) for r in fixed}==grid
    for r in fixed:
        assert D(r['originalRub'])==D(accounts[key(r),'baseline']['totalRub'])
        parts = [q for q in groups if key(r)==key(q) and q['mode']==r['mode']]
        assert len(parts)==3 and {q['group'] for q in parts}=={'loss','other','open'}
        for col in set(r)-{'period','delay','cost','mode'}:
            assert D(r[col])==sum(D(q[col]) for q in parts)
        assert D(r['withFirstRub'])==D(r['allRub'])-D(r['missFirstRub'])
        assert D(r['withRetriesRub'])==D(r['allRub'])-D(r['firstOnlyRub'])
        assert int(r['retryFills'])==sum(int(r[k]) for k in ('retryBetter','retryWorse','retryEqual'))
        assert int(r['atOpenExposed'])<=min(int(r['exposed']),int(r['atOpen']))<=int(r['conflicts'])
    assert all(int(r['sharedMinutes'])==0 and int(r['maxOrders'])==1 for r in table('volume'))
    for method,lag in product(('last','bid'),(2,5)):
        rows = [r for r in table('week') if r['method']==method and int(r['delay'])==lag]
        losses = [r for r in rows if D(r['actual'])<0]
        assert len(rows)==20 and len(losses)==12 and sum(int(r['allSignals'])==0 for r in losses)==10
        assert sum(D(r['actual']) for r in rows)==D('-3087.036175')
        assert all(r['firstOnlyFilled']=='0' and D(r['firstOnlyNet'])==D(r['actual']) for r in rows)
        assert [r['ticker'] for r in rows if r['allFilled']=='1']==['VKCO']
    windows = table('windows')
    assert len(windows)==12 and all(int(r['eligibleNs'])==60_000_000_000 and int(r['eligibleCycle']) for r in windows)
    print('Сверены 24 расчёта счёта, 16 сравнений при тех же покупках и 20 входов недели.')


if __name__=='__main__':
    check()
