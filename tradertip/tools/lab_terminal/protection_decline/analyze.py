"""Compare decisions on unchanged entries. Future bars only settle an existing order."""
from collections import Counter
from pathlib import Path
from itertools import product
import csv, gzip, json, sys
sys.path.insert(0,str(Path(__file__).resolve().parent))
from capture import op, check, at, D, M, ensure, DOC, EV, frames, inputs, stage, PROTOCOL

RULES=('Current','Weak','Persistent')
METHODS=('last','bid')
SCOPES=('full','overlap')


def signal(point,rule):
    return point['Current'] or (rule if rule!='Current' and point[rule] else '')


def attempt(events,points,rule,delay,again,cutoff):
    attempts=[]
    ready=None
    hits=[]
    for i,p in points.items():
        kind=signal(p,rule)
        if not kind:
            continue
        now=at(events[i]['time'])
        if now>=cutoff:
            break
        hits.append(i)
        if ready and (not again or now<ready or attempts[-1]['state']=='possible'):
            continue
        ready=now+(delay+1)*M
        trial=events[i]['trials'][delay] if ready<=cutoff else dict(state='unfinished')
        attempts.append(dict(i=i,kind=kind,time=now.isoformat(),limit=events[i]['limit'],**trial))
    return hits,attempts


def independently(t,seq,raw,points,rule,delay,again,cutoff,bid):
    # Event queue over actual minute closes, including minutes omitted from signal history.
    # Settle before processing a new signal at the same minute.
    tick=D(t['tick'])
    def quote(price):
        if bid:
            price=(price*1999//(tick*2000))*tick
            return (price*1999//(tick*2000))*tick
        return (price*999//(tick*1000))*tick
    result=[]
    pending=None
    def settle(now):
        i,when,finish,limit=pending
        start=finish-M
        value=None
        if finish>now:
            flag='unfinished'
        elif start.date()!=when.date() or start not in raw:
            flag='missing'
        else:
            opening,_,_,volume=raw[start]
            price=quote(opening)
            short=volume<20*t['qty']
            if price<limit:
                flag='both' if short else 'price'
            elif short:
                flag='volume'
            else:
                flag='possible'
                value=(price*t['qty']*1999-D(t['paid'])*2001)/2000
        result.append((i,flag,value))
        return flag=='possible' or not again
    for i,(end,_,close,_) in enumerate(seq):
        now=at(end)
        if now>=cutoff:
            break
        if pending and now>=pending[2]:
            if settle(now):
                return result
            pending=None
        if not pending and i in points and (points[i]['Current'] or points[i][rule]):
            pending=i,now,now+(delay+1)*M,quote(D(close))
    if pending:
        settle(cutoff)
    return result


def path(t,seq,points,bid):
    qty,paid,tick=t['qty'],D(t['paid']),D(t['tick'])
    prior=None
    maxima=[None,None]
    lows=[None,None]
    tops=[None,None]
    last=[]
    below=0
    for i,p in points.items():
        end,_,close,_=seq[i]
        now,x=at(end),D(close)
        demand,limit=check.prices(x,tick,bid)
        ensure([demand,limit]==[D(str(p[k])) for k in ('Bid','Limit')],'quote')
        for k in (0,1):
            if not prior or (not k and now-prior>5*M) or x<=lows[k]:
                lows[k]=tops[k]=x
            else:
                tops[k]=max(tops[k],x)
            low,top=lows[k],tops[k]
            if low*qty<=paid*D('.995'):
                pct=(top-low)*qty*100/(paid-low*qty)
                maxima[k]=max(maxima[k] or D(0),pct)
        ensure([lows[0],tops[0]]==[D(str(p[k])) for k in ('Low','Top')],'path')
        if not prior or now-prior!=M:
            last=[]
            below=0
        ok=check.net(t,limit)<=-paid*D('.005')
        below=below+1 if x*qty<=paid*D('.995') and ok else 0
        falling=len(last)>=2 and last[-2]-last[-1]>=tick and last[-1]-x>=tick
        eligible=falling and now-at(t['opened'])>=10*M and p['State'] in ('watch','recovering')
        ensure(p['Weak']==(eligible and x*qty<=paid*D('.9965') and ok),'weak trigger')
        ensure(p['Persistent']==(falling and below>=10 and p['State']=='recovering' and demand<last[-1]),'persistent trigger')
        last.append(x)
        prior=now
    return maxima

def run_one(t,seq,raw,cutoff,events,points,method,rule,delay,again):
    hits,trials=attempt(events,points,rule,delay,again,cutoff)
    audit=independently(t,seq,raw,points,rule,delay,again,cutoff,method=='bid')
    ensure(audit==[(a['i'],a['state'],a.get('net')) for a in trials],'settlement')
    actual=D(t['net'])
    done=trials[-1] if trials and trials[-1]['state']=='possible' else None
    net=done['net'] if done else actual
    possible={i for i,e in enumerate(events) if e['after'] and at(e['time'])+(delay+1)*M<=cutoff and
              e['trials'][delay].get('better',False)}
    good=set(hits)&possible
    sent={a['i'] for a in trials}
    return dict(rule=rule,signals=len(hits),attempts=len(trials),filled=int(bool(done)),
                via=done['kind'] if done else '',first=trials[0]['time'] if trials else '',
                firstState=trials[0]['state'] if trials else '',executed=done['at'] if done else '',
                net=net,vsActual=net-actual,possibleAfter=len(possible),observedAfter=len(possible&set(points)),
                signalAfter=len(good),usedAfter=len(good&sent),trials=trials)


def summarize(rows):
    counters=Counter(a['state'] for r in rows for a in r['trials'])
    x={k:sum(r[k] for r in rows) for k in ('actual','net','vsActual','vsControl','signals','attempts',
                                           'filled','possibleAfter','observedAfter','signalAfter','usedAfter')}
    for baseline in ('vsActual','vsControl'):
        x[baseline+'Better']=sum(r[baseline]>0 for r in rows)
        x[baseline+'Worse']=sum(r[baseline]<0 for r in rows)
    return dict(**x,positions=len(rows),changedSign=sum((r['net']>=0)!=(r['actual']>=0) for r in rows),
                profitable=sum(r['net']>0 for r in rows),states=dict(counters))


def analyze(record):
    ensure(record['source']==stage.SOURCE and record['protocol']==PROTOCOL and
           record['tests']=={'rescue':22,'profitlock':2} and len(record['points'])==15224,'wrong capture')
    trades,bars,clocks=inputs()
    fills=op.read(EV/'protection-fills-2026-12-20/fills.json')['rows']
    prior=op.read(check.DOC/'results.json')['variants']
    ensure(len(fills)==20 and sum(D(t['net']) for t in trades)==D('-3087.0361750'),'cash')
    tapes={}
    prices={}
    for i,(t,seq,f,c) in enumerate(zip(trades,bars,fills,clocks,strict=True),1):
        ensure(i==t['index'] and all(t[k]==f[k] for k in ('index','ticker','number','qty','fees','net')) and
               at(t['opened'])==at(f['buy']['fill'])<at(f['sale']['candidate'])<=at(f['sale']['fill'])==at(t['closed']) and
               D(t['sold'])-D(t['paid'])-D(t['fees'])==D(t['net'])==check.net(t,D(t['sold'])/t['qty']),'trade')
        tapes[i]=op.tape(t,seq)
        for method in METHODS:
            prices[i,method]=op.evaluate(t,seq,tapes[i],method=='bid',c)[2]
    trace=iter(record['points'])
    rows=[]
    for method,scope,num,indices,_ in frames():
        t,seq=trades[num-1],bars[num-1]
        cutoff=at(fills[num-1]['sale']['candidate'])
        points={i:next(trace) for i in indices}
        maxima=path(t,seq,points,method=='bid')
        old=prior[method]['positions'][num-1]
        first=next((dict(kind=p['Current'],at=seq[i][0],limit=p['Limit']) for i,p in points.items() if p['Current']),None)
        ensure(old['index']==num and old['ticker']==t['ticker'] and old['current']==first,'first signal')
        no=old['category']=='noRebound'
        ensure(no==(num in (2,10,13,16,18)) and (not no or first is None),'category')
        group='noRebound' if no else 'otherLoss' if D(t['net'])<0 else 'win'
        for delay,again in product(op.DELAYS,(False,True)):
            for rule in RULES:
                r=run_one(t,seq,tapes[num],cutoff,prices[num,method],points,method,rule,delay,again)
                if rule=='Current':
                    baseline=r['net']
                rows.append(dict(index=num,ticker=t['ticker'],number=t['number'],day=at(t['opened']).date().isoformat(),
                                 exit=t['exit'],group=group,actual=D(t['net']),method=method,scope=scope,
                                 delay=delay,retry=again,recoveryPct=maxima[0],continuousPct=maxima[1],
                                 vsControl=r['net']-baseline,**r))
    ensure(next(trace,None) is None and len(rows)==960,'coverage')
    totals=[]
    for method,scope,delay,again,rule in product(METHODS,SCOPES,op.DELAYS,(False,True),RULES):
        batch=[r for r in rows if (r['method'],r['scope'],r['delay'],r['retry'],r['rule'])==(method,scope,delay,again,rule)]
        ensure(len(batch)==20,'lost comparison')
        groups={name:summarize([r for r in batch if r['group']==name]) for name in ('win','otherLoss','noRebound')}
        groups['stop']=summarize([r for r in batch if r['exit']=='stop'])
        totals.append(dict(method=method,scope=scope,delay=delay,retry=again,rule=rule,all=summarize(batch),**groups))
    return rows,totals


def save(where,rows,totals):
    def csv_file(name,items):
        with (where/name).open('x',newline='') as file:
            out=csv.DictWriter(file,fieldnames=list(items[0]),lineterminator='\n')
            out.writeheader()
            out.writerows(items)
    csv_file('positions.csv',[{k:v for k,v in r.items() if k!='trials'} for r in rows])
    attempts=[]
    for r in rows:
        base={k:r[k] for k in ('index','method','scope','delay','retry','rule')}
        for n,a in enumerate(r['trials'],1):
            attempts.append(dict(**base,n=n,**{k:a.get(k,'') for k in
                            ('i','kind','time','limit','state','at','open','price','vol','net')}))
    csv_file('attempts.csv',attempts)
    with (where/'summary.json').open('x') as f:
        json.dump(totals,f,default=str,indent=2,sort_keys=True)
        f.write('\n')


if __name__=='__main__':
    trace=json.loads(gzip.decompress((DOC/'trace.json.gz').read_bytes()))
    save(Path(sys.argv[1]),*analyze(trace))

