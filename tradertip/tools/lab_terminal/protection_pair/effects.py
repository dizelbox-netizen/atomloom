"""Separate the paired exit comparison from the results of deployable cash constraints."""
from collections import Counter,defaultdict
from decimal import Decimal as D
from fractions import Fraction as Q
import csv
import gzip
from pathlib import Path
import sys

sys.path.insert(0,str(Path(__file__).resolve().parent))
from pair_audit import DOC,KEYS,archive,check,key,table,write


def read(name):
    path=DOC/name
    with (gzip.open(path,'rt') if name.endswith('.gz') else path.open()) as f:
        return list(csv.DictReader(f))


def header(k):
    return dict(zip(KEYS,k,strict=True))


def identity(x):
    return x['ticker'],x['strategy'],x['opened'],D(x['entry'])


def total(rows,name):
    return sum((D(x[name]) for x in rows),D(0))


def cash(k,rows,arm):
    check(len(rows)==int(arm['entries']) and sum(bool(r['closed']) for r in rows)==int(arm['closed']),'purchase count')
    check(all(key(r)==k and D(r['total'])==D(r['net'])+D(r['mark']) for r in rows),'account identity')
    check(all(x['closed'] and x['closed']<=y['decision']<y['opened'] for x,y in zip(rows,rows[1:])),'overlapping cash')
    check(total(rows,'total')==D(arm['net']) and total(rows,'net')==D(arm['closedRub']),'cash')
    check(D(arm['gross'])-D(arm['executionCosts'])==D(arm['closedRub']),'costs')
    check(sum(int(r['shares']) for r in rows if not r['closed'])==int(arm['residualShares']),'shares')


def category(k,name,rows):
    changes=[D(x['benefit']) for x in rows]
    check(total(rows,'total')-total(rows,'formulaTotal')==sum(changes),'paired delta')
    def count(condition):
        return sum(condition(D(r['total']),D(r['formulaTotal'])) for r in rows)
    return dict(**header(k),group=name,purchases=len(rows),losses=count(lambda a,b:a<0),
                better=sum(x>0 for x in changes),worse=sum(x<0 for x in changes),flat=sum(x==0 for x in changes),
                smallerLoss=count(lambda a,b:b<a<0),largerLoss=count(lambda a,b:a<b<0),
                lostProfit=count(lambda a,b:0<=a<b),rescued=count(lambda a,b:b<0<=a),
                turnedLoss=count(lambda a,b:a<0<=b),realized=total(rows,'total'),alternative=total(rows,'formulaTotal'),
                help=sum(x for x in changes if x>0),harm=sum(x for x in changes if x<0),benefit=sum(changes),
                withoutFiveBest=sum(changes)-sum(sorted((x for x in changes if x>0),reverse=True)[:5]))


def position_effects(k,rows):
    windows=[]
    for r in rows:
        check(D(r['total'])-D(r['formulaTotal'])==D(r['benefit']),'position outcome')
        if r['state']=='none':
            check(r['sameSales']=='1' and not D(r['benefit']),'unaffected purchase')
        if r['state']=='filled' and D(r['total'])>0 and r['closed'] and r['formulaClosed']>r['closed']:
            windows.append(r)
    # A later purchase may overlap several independent copies. Attribute it
    # only once, to the latest eligible profitable protective sale.
    later=[]
    for r in rows:
        prior=[w for w in windows if w['closed']<=r['decision']<w['formulaClosed']]
        if not prior:
            continue
        w=max(prior,key=lambda x:x['closed'])
        same=w['ticker']==r['ticker']
        group='samePair' if same and w['strategy']==r['strategy'] else 'sameStock' if same else 'otherStock'
        later.append(dict(**header(k),previous=w['opened'],sold=w['closed'],formulaClosed=w['formulaClosed'],
                          previousTicker=w['ticker'],previousStrategy=w['strategy'],previousNet=w['total'],
                          decision=r['decision'],opened=r['opened'],ticker=r['ticker'],strategy=r['strategy'],
                          group=group,windows=len(prior),net=r['net'],mark=r['mark'],total=r['total']))
    groups=[category(k,'all',rows)]
    for name in ('none','expired','filled','standard','rebound_exit','profit_exit'):
        groups.append(category(k,name,[r for r in rows if name in (r['state'],r['kind'])]))
    return groups,later,len(windows)


def attempts(k,rows,events):
    index=defaultdict(list)
    for x in events:
        index[x['opened']].append(x)
    blocks=[]
    reasons=Counter()
    for r in rows:
        seq=index.pop(r['opened'],[])
        check(len(seq)==int(r['attempts']),'attempt count')
        for n,x in enumerate(seq,1):
            check(x['ticker']==r['ticker'] and x['strategy']==r['strategy'] and x['shares']==r['shares'] and
                  int(x['attempt'])==n and r['opened']<x['signal']<x['source']<x['resolved'],'attempt binding')
            if n>1:
                check(seq[n-2]['resolved']<=x['signal'] and seq[n-2]['reason']!='filled','parallel order')
            if not int(x['volume']):
                code='no_print'
            elif D(x['price'])<D(x['limit']):
                code='both' if int(x['offered'])<int(r['shares']) else 'price'
            else:
                code='volume' if int(x['offered'])<int(r['shares']) else 'filled'
            check(x['reason']==code,'reason')
            reasons[code]+=1
            if x['signal']<r['formulaAt']<x['resolved']:
                blocks.append(dict(**header(k),ticker=r['ticker'],strategy=r['strategy'],opened=r['opened'],
                       attempt=x['attempt'],signal=x['signal'],reason=code,resolved=x['resolved'],
                       formulaAt=r['formulaAt'],formulaClosed=r['formulaClosed'],closed=r['closed'],
                       state=r['state'],kind=r['kind'],total=r['total'],formulaTotal=r['formulaTotal'],benefit=r['benefit']))
        expected='none' if not seq else 'filled' if seq[-1]['reason']=='filled' else 'expired'
        check(r['state']==expected,'state')
    check(not index,'orphan order')
    changed={x['opened'] for x in rows if x['state']=='expired' and not int(x['sameSales'])}
    check(changed<={x['opened'] for x in blocks},'unexplained delayed sale')
    return dict(**header(k),signals=len(events),**{k:reasons[k] for k in ('filled','price','volume','both','no_print')},
                waiting=len(blocks),expirationChanged=len(changed)),blocks


def decompose(k,paired,formula):
    a={identity(x):x for x in paired if x['closed']}
    b={identity(x):x for x in formula if x['closed']}
    check(len(a)==sum(bool(x['closed']) for x in paired) and len(b)==sum(bool(x['closed']) for x in formula),'duplicates')
    same=a.keys()&b.keys()
    price=size=Q()
    exact=0
    for ident in sorted(same):
        x,y=a[ident],b[ident]
        q1,q2=int(x['shares']),int(y['shares'])
        u,v=Q(x['net'])/q1,Q(y['net'])/q2
        common=min(q1,q2)
        price+=common*(u-v)
        size+=(q1-common)*u-(q2-common)*v
        if q1==q2:
            check(x['formulaClosed']==y['closed'] and D(x['formulaTotal'])==D(y['total']) and
                  x['formulaParts']==y['parts'],'different outcome at identical size')
            exact+=1
    onlyA=sum((D(a[t]['net']) for t in a.keys()-same),D(0))
    onlyB=sum((D(b[t]['net']) for t in b.keys()-same),D(0))
    residual=total(paired,'mark')-total(formula,'mark')
    change=total(paired,'total')-total(formula,'total')
    check(price+size+Q(onlyA-onlyB+residual)==Q(change),'unexplained cash')
    def amount(q):
        return (D(q.numerator)/D(q.denominator)).quantize(D('.000000001'))
    return dict(**header(k),commonClosed=len(same),sameSize=exact,exitPrice=amount(price),size=amount(size),
                onlyProtectedCount=len(a)-len(same),onlyFormulaCount=len(b)-len(same),onlyProtectedNet=onlyA,
                onlyFormulaNet=onlyB,composition=onlyA-onlyB,mark=residual,delta=change)


def compare():
    modes=('paired','formula','pause')
    data={m:read(m+'.csv.gz') for m in modes}
    accounts={m:{key(x):x for x in read(m+'-accounts.csv')} for m in modes}
    events=read('attempts.csv.gz')
    bykind,orders,waiting,newbuys,changes,summary=[],[],[],[],[],[]
    for k in accounts['paired']:
        p,f,h=([r for r in data[m] if key(r)==k] for m in modes)
        a,b,c=(accounts[m][k] for m in modes)
        for rows,arm in ((p,a),(f,b),(h,c)):
            cash(k,rows,arm)
        parts,later,windows=position_effects(k,p)
        bykind.extend(parts)
        newbuys.extend(later)
        counts,crossed=attempts(k,p,[r for r in events if key(r)==k])
        check(counts['filled']==int(a['protected']),'protected fills')
        orders.append(counts)
        waiting.extend(crossed)
        changes.append(decompose(k,p,f))
        good=(min(D(c[t]) for t in ('net','closedRub','withoutFiveDays'))>0 and int(c['closed'])>=20
              and int(c['residualShares'])==0 and D(c['drawdownPct'])<=D(a['drawdownPct']))
        summary.append(dict(**header(k),protected=a['net'],formula=b['net'],pause=c['net'],
            pairedBenefit=parts[0]['benefit'],portfolioBenefit=D(a['net'])-D(b['net']),
            protectedGrossDelta=D(a['gross'])-D(b['gross']),protectedCostDelta=D(a['executionCosts'])-D(b['executionCosts']),
            pauseBenefit=D(c['net'])-D(a['net']),pauseVsFormula=D(c['net'])-D(b['net']),
            pauseGrossDelta=D(c['gross'])-D(a['gross']),pauseCostDelta=D(c['executionCosts'])-D(a['executionCosts']),
            profitableEarly=windows,replaced=len(later),replacementNet=total(later,'total'),
            matchedPair=sum(r['group']=='samePair' for r in later),
            matchedPairNet=total([r for r in later if r['group']=='samePair'],'total'),passed=good))
    check(len(summary)==8 and sum(x['signals'] for x in orders)==len(events),'all accounts')
    return {'effects.csv':table(bykind),'resolutions.csv':table(orders),'waiting.csv':table(waiting),
        'following.csv.gz':archive(newbuys),'composition.csv':table(changes),'comparison.csv':table(summary)}


if __name__=='__main__':
    check(sys.argv[1:] in ([],['--save']),'arguments')
    write(compare(),len(sys.argv)>1)
    print('Проверены защитные продажи, пересечения заявок и деньги на 24 счетах.')
