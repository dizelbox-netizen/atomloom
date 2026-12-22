"""Rebuild the comparisons and weekly re-entry evidence from independently pinned receipts."""
from itertools import groupby
from datetime import datetime
from decimal import Decimal as D
from hashlib import sha256
from pathlib import Path
import csv
import gzip
import io
import json
import sys

DOC=Path(__file__).resolve().parents[3]/'docs/ui-audit/evidence/protection-morning-2026-12-21'
OLD=DOC.parent/'protection-before-2026-12-21'
FIELDS=('period','delay','cost')


def table(path):
    with (gzip.open(path,'rt') if path.suffix=='.gz' else path.open()) as f:
        return list(csv.DictReader(f))


def store(name,items):
    buf=io.StringIO()
    w=csv.DictWriter(buf,fieldnames=list(items[0]),lineterminator='\n')
    w.writeheader()
    w.writerows(items)
    data=buf.getvalue().encode()
    if sys.argv[1:]:
        with (DOC/name).open('xb') as f:
            f.write(data)
    else:
        assert (DOC/name).read_bytes()==data


def week():
    prior={}
    result=[]
    trades=json.loads((DOC.parent/'proactive-week-2026-12-20/trades.json').read_bytes())['cases']
    for b,t in zip(table(OLD/'entries.csv'),trades,strict=True):
        assert all(b[k]==str(t[k]) for k in ('index','ticker','number','decision','qty'))
        assert b['fill']==t['opened'] and D(b['net'])==D(t['net'])==D(b['gross'])-D(b['fees'])
        x=prior.get(b['ticker'])
        later=bool(x and x['closed'][:10]==b['decision'][:10])
        if later:
            gap=datetime.fromisoformat(b['decision'])-datetime.fromisoformat(x['closed'])
            assert gap.total_seconds()>=0
        result.append(dict(index=b['index'],ticker=b['ticker'],strategy=b['number'],decision=b['decision'],
                           above=b['trendOK'],category=b['category'],exit=t['exit'],gross=b['gross'],
                           fees=b['fees'],net=b['net'],prior=x['index'] if later else '',
                           afterLock=int(later and x['exit']=='profitLock'),
                           seconds=gap.total_seconds() if later else '',
                           priorNet=x['net'] if later else ''))
        prior[b['ticker']]=t
    after=[r for r in result if r['afterLock']]
    assert len(result)==20 and sum(bool(r['prior']) for r in result)==6
    assert [int(r['index']) for r in after]==[6,10] and all(r['above']=='1' for r in after)
    assert sum(D(r['priorNet']) for r in after)==D('1085.2394')
    assert sum(D(r['net']) for r in after)==D('-1411.7595')
    return result


def key(row):
    return tuple(row[k] for k in FIELDS)


def rebuys():
    results=[]
    positions=table(DOC/'positions.csv.gz')
    for (k,mode),group in groupby(positions,lambda t:(key(t),t['mode'])):
        previous={}
        matching=[]
        for r in group:
            prev=previous.get(r['ticker'])
            if prev:
                assert prev['closed'] and prev['closed']<=r['at']
            same=bool(prev and prev['closed'][:10]==r['at'][:10])
            protected=same and prev['filled']=='1'
            assert int(r['rebuy'])==same and int(r['afterProtection'])==protected
            assert int(r['sameStrategy'])==(same and r['strategy']==prev['strategy'])
            if (protected and D(prev['net'])>0 and r['sameStrategy']=='1' and
                    r['state']=='above' and r['closed']):
                matching.append(r)
            previous[r['ticker']]=r
        for label in ('all','VKCO135'):
            group=[r for r in matching if label=='all' or (r['ticker']=='VKCO' and r['strategy']=='135')]
            results.append(dict(period=k[0],delay=k[1],cost=k[2],mode=mode,group=label,closed=len(group),
                                losses=sum(D(r['net'])<0 for r in group),net=sum(D(r['net']) for r in group)))
    assert len(results)==32
    return results


def accounts():
    scope=json.loads((DOC/'scope.json').read_bytes())
    past=json.loads((OLD/'scope.json').read_bytes())
    assert scope['protocol']==sha256((DOC/'PROTOCOL.md').read_bytes()).hexdigest()
    assert scope['selection']==past['selection'] and scope['original']==past['original']
    assert scope['program'] not in (past['program'],scope['original'])
    assert not any(scope[k] for k in ('installed','executionAuthorized','validatedOOS','passed'))
    for curr,prev in zip(scope['receipts'],past['receipts'],strict=True):
        assert curr['period']==prev['period'] and curr['baseline']==prev['baseline']
        assert curr['trend']==curr['repeat'] and curr['trend'] not in (prev['trend'],prev['baseline'])
    old={(key(x),x['mode']):x for x in table(OLD/'accounts.csv')}
    arms={(key(x),x['mode']):x for x in table(DOC/'accounts.csv')}
    changes={key(x):x for x in table(DOC/'changes.csv')}
    pieces={(key(x),x['mode'],x['group']):x for x in table(DOC/'components.csv')}
    original={key(x):x for x in table(DOC/'comparison.csv')}
    tickets=table(DOC/'positions.csv.gz')
    assert len(arms)==len(old)==16 and len(changes)==len(original)==8 and len(pieces)==160
    assert len(tickets)==sum(int(r['entries']) for r in arms.values())
    report=[]
    for k,r in original.items():
        a,c=arms[k,'baseline'],arms[k,'trend']
        b=old[k,'trend']
        assert D(a['net'])==D(old[k,'baseline']['net'])==D(r['originalNet'])
        assert D(c['net'])==D(r['changedNet'])<0 and r['passed']=='False'
        delta=changes[k]
        assert D(delta['total'])==D(c['net'])-D(a['net'])==D(r['sharedChange'])
        assert sum(D(delta[f]) for f in ('size','sale','added','removed','mark'))==D(delta['total'])
        for arm in (a,c):
            x=pieces[k,arm['mode'],'all']
            group=[t for t in tickets if key(t)==k and t['mode']==arm['mode']]
            assert int(arm['entries'])==len(group)==int(x['entries'])
            assert int(arm['buysWithoutHistory'])==sum(t['state']=='insufficient' for t in group)
            assert int(arm['closed'])==sum(bool(t['closed']) for t in group)==int(x['closed'])
            assert sum(int(t['shares']) for t in group if not t['closed'])==int(arm['residualShares'])
            assert sum(int(t['filled']) for t in group)==int(arm['protected'])
            assert sum(int(t['afterProtection']) for t in group)==int(x['afterProtection'])
            for field in ('net','gross','fees','spread','slip','rounding','mark','dividends'):
                assert D(x[field])==sum(D(t[field]) for t in group)
            assert D(x['gross'])==D(arm['gross']) and D(x['net'])==D(arm['closedRub'])
            assert sum(D(x[f]) for f in ('fees','spread','slip','rounding'))==D(arm['executionCosts'])
            assert D(x['net'])+D(x['mark'])+D(x['dividends'])==D(arm['net'])
            if arm is c:
                assert all(t['state']!='not_above' for t in group)
                assert int(c['blocked'])==int(c['below'])>0
            for name in ('all','above','short','aboveRebuy','aboveFirst','aboveAfterProtection'):
                z=pieces[k,arm['mode'],name]
                assert sum(int(z[f]) for f in ('noSignalLosses','expiredOnlyLosses','protectedLosses'))==int(z['losses'])
        report.append(dict(period=k[0],delay=k[1],cost=k[2],baseline=a['net'],session=b['net'],morning=c['net'],
                           vsBaseline=delta['total'],vsSession=D(c['net'])-D(b['net']),
                           fixed=r['fixedNet'],replacementEffect=D(c['net'])-D(r['fixedNet']),
                           entries=c['entries'],short=c['buysWithoutHistory'],sessionEntries=b['entries'],
                           sessionShort=b['buysWithoutHistory'],beforeDrawdown=a['drawdownPct'],
                           afterDrawdown=c['drawdownPct'],withoutFive=c['withoutFiveDays']))
    return report


if __name__=='__main__':
    if not __debug__ or sys.argv[1:] not in ([],['--save']):
        raise ValueError('arguments')
    store('week.csv',week())
    store('comparison3.csv',accounts())
    store('rebuys.csv',rebuys())
    print('Проверены 20 решений, 8 сравнений, все исполнения и остатки.')
