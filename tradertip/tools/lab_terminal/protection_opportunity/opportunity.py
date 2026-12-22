"""Optimistic feasibility of independent single sales. Never submits or selects a trade."""
import csv
from hashlib import sha256
import json
import os
from pathlib import Path
import sys
from decimal import Decimal as D, ROUND_CEILING
from collections import Counter

HERE=Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent/'protection_costs'))
import check
from check import ROOT, ensure, at, M, write
from weekly_capture import minutes
sys.path.insert(0,str(HERE))
from refresh import series

DOC=check.DOC.parent/'protection-opportunity-2026-12-20'
PROTOCOL='6a10bb4c30f26a2ef60ca7619a3c7ffb1ecf4ec6d66eec3b676c69651ca02666'
DELAYS=(2,5)
read=lambda f:json.loads(f.read_bytes())


def tape(t,seq):
    begin,end=at(t['opened']),at(t['closed'])
    ensure('2026-12-14'<=begin.date().isoformat()<=end.date().isoformat()<='2026-12-20','unexpected day')
    ensure(t['ticker'] in ('VKCO','OZON','MAGN','LKOH') and minutes(t['ticker'],begin,end)==seq,'different source')
    rows={}
    for day in sorted({(at(b[0])-M).date() for b in seq}):
        f=ROOT/'ai_strategy_data/raw'/day.strftime('%Y/%m/%d')/(t['ticker']+'.txt')
        ensure(f.resolve()==f,'unexpected input')
        for line in f.read_text(encoding='utf-8-sig').splitlines():
            stamp,o,h,l,c,v,meta=line.split('\t')
            tm=at(stamp)
            if begin<=tm and tm+M<=end and D(v)>0:
                ensure(tm not in rows and D(l)<=D(o)<=D(h),'source price')
                rows[tm]=(D(o),D(h),D(c),int(D(v)))
    ensure([(k+M,h,c,v) for k,(_,h,c,v) in rows.items()]==[(at(d),D(h),D(c),v) for d,h,c,v in seq], 'time or volume')
    return rows


def price(px,tick,bid):
    # Cross-check rounded prices in integer units of a ten-millionth of a ruble.
    value=check.prices(px,tick,bid)[1]
    num=int(px*10**7)
    den=int(tick*10**7)
    ensure(D(num)==px*10**7 and D(den)==tick*10**7,'precision')
    ticks=(num*1999//(den*2000))*1999//2000 if bid else num*999//(den*1000)
    ensure(value==ticks*tick,'integer price')
    return value


def evaluate(t,seq,rows,bid,by_clock):
    paid,actual,tick,qty=D(t['paid']),D(t['net']),D(t['tick']),t['qty']
    net=lambda p: check.net(t,p)
    ensure(abs(net(D(t['sold'])/qty)-actual)<D('.000001'),'actual cash')
    zero=(paid*D(2001)/(D(1999)*qty*tick)).to_integral_value(rounding=ROUND_CEILING)*tick
    ensure(net(zero)>=0>net(zero-tick),'break-even price')
    first=None
    results=[]
    keys=set(by_clock['overlap'])
    ensure(len(seq)==by_clock['minutes'] and by_clock['index']==t['index'] and
           by_clock['ticker']==t['ticker'] and all(0<=k<len(seq) for k in keys),'intervals')
    for i,(end,high,close,_) in enumerate(seq):
        tm=at(end)
        if first is None and D(close)*qty<=paid*D('.995'):
            first=tm
        limit=price(D(close),tick,bid)
        record=dict(time=end, after=first is not None, overlap=i in keys, limit=limit,
                    peakOK=D(high)>=zero, limitOK=limit>=zero, trials={})
        for delay in DELAYS:
            start=tm+delay*M
            if tm.date()!=start.date() or start not in rows:
                record['trials'][delay]=dict(state='missing')
                continue
            ensure(tm<start<start+M<=at(t['closed']),'late fill')
            opening,_,_,volume=rows[start]
            px=price(opening,tick,bid)
            price_ok,volume_ok=px>=limit,volume>=20*qty
            state='possible' if price_ok and volume_ok else 'volume' if price_ok else 'price' if volume_ok else 'both'
            item=dict(state=state,open=opening,price=px,vol=volume,at=start.isoformat())
            if state=='possible':
                amount=net(px)
                ensure((px>=zero)==(amount>=0),'profit sign')
                item.update(net=amount,nonnegative=amount>=0,better=amount>actual)
            record['trials'][delay]=item
        results.append(record)
    return first,zero,results


def summarize(items,delays):
    possible=[]
    states=Counter()
    for r in items:
        attempts=[r['trials'][d] for d in delays]
        if len(delays)==1:
            states[attempts[0]['state']]+=1
        if all(v['state']=='possible' for v in attempts):
            possible.append((r,min(v['net'] for v in attempts), all(v['better'] for v in attempts)))
    good=[entry for entry in possible if entry[1]>=0]
    def witness(r):
        return dict(time=r['time'],limit=r['limit'],trials={k:r['trials'][k] for k in delays})
    return dict(total=len(items),states=dict(states),possible=len(possible),nonnegative=len(good),
                byLimit=sum(r['limitOK'] for r,_,_ in possible),better=sum(b for _,_,b in possible),
                firstZero=witness(good[0][0]) if good else None,
                bestWorstNet=max((amount for _,amount,_ in possible),default=None))


def one(t,seq,r,why):
    rows=tape(t,seq)
    out=dict(index=t['index'],ticker=t['ticker'],strategy=t['number'],opened=t['opened'],closed=t['closed'],
             actual=t['net'],category=why,qty=t['qty'],minutes=len(seq),versions={})
    for method in ('last','bid'):
        first,zero,events=evaluate(t,seq,rows,method=='bid',r)
        out.update(firstDrop=first.isoformat() if first else None, breakEven=zero,
                   highOK=any(e['peakOK'] for e in events))
        profiles={}
        for name,selection in [('all',events),('after',[e for e in events if e['after']]),
                               ('overlap',[e for e in events if e['overlap']]),
                               ('overlapAfter',[e for e in events if e['overlap'] and e['after']])]:
            profiles[name]=dict(limitOK=sum(e['limitOK'] for e in selection),
                                two=summarize(selection,(2,)),five=summarize(selection,(5,)),
                                both=summarize(selection,DELAYS))
        out['versions'][method]=profiles
    return out


def run(dest):
    ensure(sha256((DOC/'PROTOCOL.md').read_bytes()).hexdigest()==PROTOCOL,'protocol changed')
    trades=check.audit.read('trades.json')['cases']
    seqs,clocks=series(DOC)
    costs=read(check.DOC/'results.json')['variants']['last']['positions']
    records=[]
    for t,s,c,rule in zip(trades,seqs,clocks,costs,strict=True):
        ensure(rule['ticker']==t['ticker'] and rule['index']==t['index'],'signal match')
        records.append(one(t,s,c,rule['category']))
    ensure(len(records)==20 and sum(r['minutes'] for r in records)==3931,'cohort')
    write(dest/'opportunities.json',dict(executionAuthorized=False,validatedOOS=False,protocol=PROTOCOL,positions=records))
    with (dest/'cases.csv').open('x',encoding='utf-8-sig',newline='') as stream:
        w=csv.writer(stream,delimiter=';')
        w.writerow(['Вход','Бумага','Стратегия','Куплено МСК','Факт ₽','Цена безубыточности','Хватало максимума',
                    'Первое снижение на 0,5% МСК','Вариант','Минуты','Задержка','Решений','Прошли лимит и объём',
                    'Покрыты расходы по лимиту','Покрыты расходы по цене модели','Лучше факта','Первая возможность в ноль МСК'])
        for r in records:
            for method,cases in r['versions'].items():
                for name,subset in cases.items():
                    for kind,delay in [('two','2'),('five','5'),('both','2 и 5')]:
                        d=subset[kind]
                        w.writerow([r['index'],r['ticker'],r['strategy'],r['opened'],r['actual'],r['breakEven'],
                                    int(r['highOK']),r['firstDrop'],method,name,delay,d['total'],d['possible'],
                                    d['byLimit'],d['nonnegative'],d['better'],(d['firstZero'] or {}).get('time')])
    for method in ('last','bid'):
        for group in ('all','overlap','after','overlapAfter'):
            losses=[r for r in records if D(r['actual'])<0]
            selected=[r['versions'][method][group] for r in losses]
            print(method,group,'limit',sum(bool(v['limitOK']) for v in selected))
            for name in ('two','five','both'):
                print(name,[(code,[r['index'] for r,s in zip(losses,selected,strict=True) if s[name][code]])
                           for code in ('nonnegative','byLimit','better')])


if __name__=='__main__':
    os.umask(0o077)
    run(Path(sys.argv[1]))
