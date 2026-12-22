"""Fast receipt consistency checks. No network or compilation."""
from collections import Counter
from datetime import datetime
from decimal import Decimal as D
import csv
import gzip
from hashlib import sha256
import json
from pathlib import Path
import sys

DOC=Path(__file__).resolve().parents[3]/'docs/ui-audit/evidence/protection-before-2026-12-21'
EV=DOC.parent


def read(path):
    with (gzip.open(path,'rt') if path.suffix=='.gz' else path.open()) as handle:
        return list(csv.DictReader(handle))


def week():
    items=read(DOC/'entries.csv')
    bars=read(DOC/'prices.csv')
    prev=json.loads((EV/'proactive-week-2026-12-20/trades.json').read_bytes())['cases']
    assert len(items)==20
    for i,(r,b,t) in enumerate(zip(items,bars,prev,strict=True),1):
        assert i==int(r['index'])==int(b['index'])==t['index']
        assert all(str(t[k])==r[k] for k in ('ticker','number','qty','decision'))
        assert b['ticker']==r['ticker'] and b['zeroVolume']==b['otherRows']=='0'
        assert D(b['last'])==D(r['price']) and r['trendOK']==b['trendOK']
        assert int(r['trendDown'])+int(b['trendOK'])==1
        assert (D(b['last'])>D(b['average']))==bool(int(b['trendOK']))
        assert r['trendBars']=='20' and r['stepMinutes']=='5'
        times=[datetime.fromisoformat(r[k]) for k in ('barEnd','observed','decision','attempt','fill')]
        assert times==sorted(times) and times[-1]==datetime.fromisoformat(t['opened'])
        assert D(r['net'])==D(t['net'])==D(r['gross'])-D(r['fees'])
    skipped=[r for r in items if r['trendDown']=='1']
    assert [int(r['index']) for r in skipped]==[2,11,13,15,16,17,19]
    assert sum(min(0,D(r['net'])) for r in skipped)==D('-3609.996375')
    assert sum(max(0,D(r['net'])) for r in skipped)==D('318.97915')
    assert sum(D(r['net']) for r in items if r['trendOK']=='1')==D('203.98105')
    assert [t['index'] for t in prev if t['exit']=='stop']==[2,16]
    assert [r['index'] for r in skipped if r['category']=='noRebound']==['2','13','16']
    assert [r['index'] for r in items if r['trendOK']=='1' and r['category']=='noRebound']==['10','18']
    print('Подтверждены 20 покупок и два аварийных стопа ниже средней.')


def key(r):
    return r['period'],r['delay'],r['cost']


def historical():
    scope=json.loads((DOC/'scope.json').read_bytes())
    assert scope['protocol']==sha256((DOC/'PROTOCOL.md').read_bytes()).hexdigest()
    assert not any(scope[k] for k in ('installed','executionAuthorized','validatedOOS','passed'))
    assert scope['program']!=scope['original']
    assert {r['period'] for r in scope['receipts']}=={'early','late'}
    assert all(r['trend']==r['repeat']!=r['baseline'] for r in scope['receipts'])
    prior={key(r):r for r in read(EV/'entry-clock-2026-12-20/portfolio/scenarios.csv') if r['group']=='control'}
    accounts=read(DOC/'accounts.csv')
    arms={(key(r),r['mode']):r for r in accounts}
    buys=read(DOC/'purchases.csv.gz')
    summary=read(DOC/'comparison.csv')
    assert len(prior)==len(summary)==8 and len(accounts)==len(arms)==16
    assert {key(r) for r in summary}==prior.keys()
    assert sum(r['mode']=='baseline' for r in buys)==3216
    assert all((key(r),r['mode']) in arms for r in buys)
    for row in summary:
        k=key(row)
        a,b=arms[k,'baseline'],arms[k,'trend']
        for field in ('net','closedRub','closed','drawdownPct','residualShares'):
            assert D(a[field])==D(prior[k][field])
        assert any(v['baseline']==prior[k]['receipt'] for v in scope['receipts'] if v['period']==k[0])
        assert D(row['originalNet'])==D(a['net'])<D(row['changedNet'])==D(b['net'])<0
        assert D(b['net'])-D(a['net'])==D(row['sharedChange'])
        assert D(b['drawdownPct'])<D(a['drawdownPct']) and row['passed']=='False'
        sets=[]
        for arm in (a,b):
            group=[r for r in buys if key(r)==k and r['mode']==arm['mode']]
            assert len(group)==int(arm['entries'])
            counts=Counter(r['state'] for r in group)
            assert set(counts)<={'above','not_above','insufficient'}
            assert counts['insufficient']==int(arm['buysWithoutHistory'])
            assert D(arm['gross'])-D(arm['executionCosts'])==D(arm['closedRub'])
            assert arm['entries']==str(int(arm['closed'])+int(int(arm['residualShares'])>0))
            if arm is a:
                neg=[D(r['originalNet']) for r in group if r['state']=='not_above']
                assert len(neg)==int(row['fixedSkipped'])
                assert sum(max(v,0) for v in neg)==D(row['fixedLostProfit'])
                assert -sum(min(v,0) for v in neg)==D(row['fixedAvoidedLoss'])
                assert -sum(neg)==D(row['fixedChange'])==D(row['fixedNet'])-D(a['net'])
                assert sum(D(r['originalNet']) for r in group)==D(a['net'])
            else:
                assert not counts['not_above'] and int(arm['blocked'])==int(arm['below'])>0
            sets.append({(r['ticker'],r['strategy'],r['at']) for r in group})
        first,second=sets
        assert (len(first&second),len(first-second),len(second-first))==tuple(int(row[k]) for k in ('sameChoice','onlyOriginal','onlyChanged'))
    print('Сверены восемь сравнений и все покупки общего счёта.')


def morning():
    rows=read(DOC/'morning.csv')
    added=read(DOC/'morning-entries.csv.gz')
    groups={(key(r),r['window']):r for r in rows}
    assert len(groups)==len(rows)==24 and len(added)==1169
    assert sum(int(r['bars'])==20 for r in added)==938
    for x in read(DOC/'comparison.csv'):
        k=key(x)
        base,full,extra=(groups[k,g] for g in ('session','extended','extra'))
        assert D(base['remainingNet'])==D(x['fixedNet'])
        assert D(full['remainingNet'])==D(x['fixedNet'])+D(extra['change'])<0
        assert base['unknown']==extra['entries'] and full['unknown']==extra['unknown']
        assert sum(D(r['net']) for r in added if key(r)==k)==D(base['unknownNet'])
        assert D(extra['change'])>0
        for r in (base,full,extra):
            assert int(r['above'])+int(r['belowOrEqual'])+int(r['unknown'])==int(r['entries'])
            assert D(r['avoided'])-D(r['missed'])==D(r['change'])==-D(r['belowOrEqualNet'])
            expected=base['unknownNet'] if r is extra else x['originalNet']
            assert D(r['aboveNet'])+D(r['belowOrEqualNet'])+D(r['unknownNet'])==D(expected)
    print('Для 938 из 1 169 покупок добавлены цены до 10:00 МСК.')


if __name__=='__main__':
    if not __debug__:
        raise ValueError('enable assertions')
    week()
    if sys.argv[1:]!=['--week']:
        historical()
        morning()
