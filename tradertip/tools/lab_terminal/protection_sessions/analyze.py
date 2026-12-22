"""One row per holding minute, including rows missing from the final archive."""
from pathlib import Path
from decimal import Decimal as D
from collections import Counter,defaultdict
from functools import lru_cache
from hashlib import sha256
import csv,io,gzip,json,sys
sys.path.insert(0,str(Path(__file__).resolve().parent))
from schedule import RAW,MINUTE,build,segments,combined,ns,load
from windows import book,DOC,PRIOR,DATA,ensure,at
from exposure import minutes,M,candles

PROTOCOL='497df0d35f3f0980725c1a2ba0506d9e510ad39e062e631589792ad9564a89d3'


def packed(name):
    return json.loads(gzip.decompress((DOC/name).read_bytes()))


def table(rows):
    out=io.StringIO()
    writer=csv.DictWriter(out,fieldnames=rows[0].keys(),lineterminator='\n')
    writer.writeheader()
    writer.writerows(rows)
    return out.getvalue().encode()


def archives(index):
    @lru_cache(maxsize=None)
    def read(symbol,date):
        day=date.strftime('%Y/%m/%d')
        path=RAW/day/(symbol+'.txt')
        folder=RAW/'verified'/day
        versions=sorted(folder.glob(symbol+'-*.txt'))
        ensure(len(versions)==1,'unexpected number of day versions')
        verified=versions[0]
        ensure(path.resolve()==path and verified.resolve()==verified,'redirected day')
        pin=sha256(verified.read_bytes()).hexdigest()
        ensure(verified.name==symbol+'-'+pin+'.txt','unverified daily prices')
        # Check source and archived versions independently, retaining the original
        # spelling of timestamps so a dropped or reordered minute cannot go unnoticed.
        a,b=[dict((line.split('\t',1)[0],line.split('\t')[1:6]) for line in f.read_text(encoding='utf-8-sig').splitlines())
             for f in (path,verified)]
        ensure(len(a)==len(b)==len(verified.read_text().splitlines()) and a.keys()==b.keys(),'different minute keys')
        changed={at(t)+M for t in a if a[t]!=b[t]}
        index[date.isoformat()+'/'+symbol]=dict(original=sha256(path.read_bytes()).hexdigest(),
            verified=pin,different=[t.isoformat() for t in sorted(changed)])
        return candles(RAW,symbol,date),changed
    return read


def intersect(cycles,a,b):
    return any(start<b and stop>=a for start,stop in cycles)


def classify(t,u,phase,intervals,cycles,traded):
    # Physical phase is retrospective. Only the receipt stream can admit a check.
    known=any(left<=t-MINUTE and t<=right for left,right in phase)
    order_phase=any(left<=t-MINUTE and t<right for left,right in phase)
    board='outside' if not known else 'boundary' if not order_phase else 'continuous'
    allowed=[(s['From'],s['To']) for s in intervals if s['State']=='eligible']
    blocked=sorted({s['State'] for s in intervals if s['State']!='eligible'})
    duration=sum(b-a for a,b in allowed)
    ensure(0<=duration<=u-t and (not allowed or order_phase),'inconsistent retrospect')
    overlap=intersect(cycles,t,u)
    could=any(intersect(cycles,a,b) for a,b in allowed)
    issue='none'
    if traded:
        if not allowed:
            issue=board if not order_phase else '+'.join(blocked)
        elif not could:
            issue='cycle_outside' if overlap else 'no_cycle'
        else:issue='possible'
    else:issue='no_bar'
    return dict(phase=board,calendar='full' if duration==u-t else 'partial' if duration else 'none',
           blockedBy='+'.join(blocked),eligibleNs=duration,cycleOverlap=int(overlap),
           eligibleCycle=int(could),contained=int(duration==u-t and any(t<=a<=b<u for a,b in cycles)),
           assessment=issue)


def rows():
    ensure(sha256((DOC/'PROTOCOL.md').read_bytes()).hexdigest()==PROTOCOL,'protocol')
    versions,meta=build(load(DOC/'receipts.json')[0])
    oracle=iter(packed('decisions.json.gz'))
    positions=book()
    history=load(DATA/'trades.json')[0]['cases']
    previous=load(PRIOR/'week.json')[0]['rows']
    oldbars=load(DATA/'minutes.json')[0]
    oldbars[-1]+=load(PRIOR/'late.json')[0]
    index={}
    raw=archives(index)
    data=[]
    for p,x,tr,old,bars in zip(positions,history,packed('cycles.json.gz'),previous,oldbars,strict=True):
        ensure(p['index']==x['index']==tr['index']==old['index'],'position index')
        ticker=p['ticker']
        periods=[(ns(a),ns(b)) for _,a,b in tr['intervals']]
        send,done=map(ns,tr['sending'])
        lost=D(x['net'])<0
        projected=[]
        unmatched=[]
        for time,until in minutes(p['begin'],p['end']):
            date=(time-M).date()
            candles_by_time,changed=raw(ticker,date)
            ensure(time not in changed,'different prices while held')
            candle=candles_by_time.get(time)
            traded=bool(candle and candle[-1])
            if traded:projected.append((time,*candle))
            t,u=ns(time),ns(until)
            day=str(time.date())
            v=versions[day]
            phase={r['board'] for r in v}
            parts=segments(v,ticker,t,u)
            ensure(parts==combined(next(oracle)),'different r807 outcome '+str(time))
            r=classify(t,u,phase,parts,periods,traded)
            pending=send<u and done>t and send<done
            if traded and not r['cycleOverlap']:
                unmatched.append(dict(minuteEnd=time.isoformat(),duringSubmission=pending))
            data.append(dict(index=p['index'],date=day,ticker=ticker,loss=int(lost),end=time.isoformat(),
                     until=until.isoformat(),traded=int(traded),duringSubmission=int(pending),**r))
        ensure(projected==[(at(t),D(h),D(c),v) for t,h,c,v in bars],'different bars')
        ensure(old['unmatched']==unmatched,'prior gap list')
    ensure(next(oracle,None) is None and len(data)==5805 and len(index)==17,'incomplete scope')
    return data,dict(publications=meta,series=index,executionAuthorized=False,validatedOOS=False)


def summarize(items):
    groups=defaultdict(list)
    for x in items:
        groups['all','week'].append(x)
        groups['result','loss' if x['loss'] else 'profit'].append(x)
        groups['position',x['index']].append(x)
        groups['day',x['date']].append(x)
        groups['ticker',x['ticker']].append(x)
        if x['loss'] and x['index']>12:groups['result','lossAfterUpdate'].append(x)
        if x['index'] in (2,10,13,16,18):groups['result','noRebound'].append(x)
    rows=[]
    for (which,key),g in groups.items():
        traded=[x for x in g if x['traded']]
        count=Counter(x['assessment'] for x in traded)
        inside=sum(x['phase']=='continuous' and not x['traded'] for x in g)
        missing=[x for x in traded if not x['cycleOverlap']]
        possible=sum(x['eligibleCycle'] for x in traded)
        excluded=sum(x['calendar']=='none' for x in traded)
        failed=sum(x['calendar']!='none' and not x['eligibleCycle'] for x in traded)
        ensure(count['possible']==possible and possible+excluded+failed==len(traded),'calendar allocation')
        ensure(count['outside']+count['boundary']+count['expired']+count['missing_symbol']+
               count['expired+missing_symbol']==excluded,'new reason combination')
        rows.append(dict(group=which,key=key,positions=len(set(x['index'] for x in g)),wall=len(g),
                    withoutBar=len(g)-len(traded),missingInPhase=inside,traded=len(traded),noOverlap=len(missing),
                    noOverlapAndBlocked=sum(x['calendar']=='none' for x in missing),blocked=excluded,
                    outside=count['outside'],boundary=count['boundary'],expired=count['expired'],
                    missingSymbol=count['missing_symbol'],expiredThenMissing=count['expired+missing_symbol'],
                    eligible=len(traded)-excluded,partial=sum(x['calendar']=='partial' for x in traded),
                    eligibleWithoutOverlap=failed,possible=possible,contained=sum(x['contained'] for x in traded),
                    sendingWithoutOverlap=sum(x['duringSubmission'] for x in missing)))
    return rows


def ranges(items):
    runs=[]
    for x in items:
        if x['assessment'] in ('possible','no_bar'):continue
        key=('index','ticker','assessment')
        if runs and all(x[k]==runs[-1][k] for k in key) and at(x['end'])==at(runs[-1]['last'])+M:
            runs[-1]['last']=x['end']
            runs[-1]['count']+=1
        else:
            runs.append({**{k:x[k] for k in key},'first':x['end'],'last':x['end'],'count':1})
    return runs


def outputs():
    items,meta=rows()
    groups=summarize(items)
    spans=ranges(items)
    ensure(Counter(g['group'] for g in groups)==dict(all=1,result=4,position=20,day=7,ticker=4) and
           len(items)==5805 and groups[0]['traded']==3931 and groups[0]['noOverlap']==250,'scope')
    ensure(sum(x['count'] for x in spans)+groups[0]['possible']==3931,'range allocation')
    return {'summary.csv':table(groups),'intervals.csv':table(spans),
            'minutes.csv.gz':gzip.compress(table(items),mtime=0),
            'checks.json':(json.dumps(meta,indent=2,sort_keys=True)+'\n').encode()}


if __name__=='__main__':
    for name,data in outputs().items():
        if sys.argv[1:]==['--save']:
            with (DOC/name).open('xb') as out:out.write(data)
        else:
            ensure(not sys.argv[1:] and (DOC/name).read_bytes()==data,'changed '+name)
    print('Сверены 5 805 минут, в том числе 3 931 со сделками.')
