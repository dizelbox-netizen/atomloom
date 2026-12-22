"""Check the first usable minute open after a replayed decision, independently of the live service."""
from collections import defaultdict
from decimal import Decimal as D
from hashlib import sha256
from pathlib import Path
import csv
import gzip
import io
import json
import os
import re
import runpy
import sys

HERE=Path(__file__).resolve().parent
a=runpy.run_path(str(HERE.parent/'protection_decline/analyze.py'))
c=sys.modules['capture']
op,ensure,at,EV=c.op,c.ensure,c.at,c.EV
SCHEDULE=EV/'protection-sessions-2026-12-21'
DOC=EV/'protection-clock-bounds-2026-12-21'
PROTOCOL='aa60e0d28a8973a1c5e53057c469be4ee2178a27524315e820b07144152f1e1b'
MIN=60_000_000_000
NS=1_000_000_000
COUNTS={'all':3931,'overlap':3541,'inside':3514}


def ns(s):
    parsed=at(s)
    stamp=int(parsed.replace(microsecond=0).timestamp())*NS
    tail=re.fullmatch(r'.{19}(?:\.(\d{1,9}))?(?:Z|[+-]\d\d:\d\d)',s)
    ensure(tail,'invalid time')
    return stamp+int((tail[1] or '').ljust(9,'0'))


def target(decision,lag):
    ensure(type(decision) is int and lag in (2,5),'invalid decision clock')
    return ((decision+MIN-1)//MIN+lag)*MIN


def intersection(start,stop,segments,cycles,inside):
    eligible=[(s['From'],s['To']) for s in segments if s['State']=='eligible']
    if inside and sum(y-x for x,y in eligible)!=stop-start:
        return None
    choices=[]
    for a,b in cycles:
        if inside and not start<=a<=b<stop:
            continue
        if a>=stop or b<start:
            continue
        for lo,hi in eligible:
            # Cycle endpoints are inclusive. Calendar receipts and bar windows
            # are half open. Use integer nanoseconds, also for midnight edges.
            left,right=max(lo,a,start),min(hi-1,b,stop-1)
            if left<=right:
                choices.append((left,right))
    return min(choices,default=None)


def readgz(p):
    return json.loads(gzip.decompress(p.read_bytes()))


def windows():
    cycles={v['index']:[(ns(a),ns(b)) for _,a,b in v['intervals']] for v in readgz(SCHEDULE/'cycles.json.gz')}
    ensure(len(cycles)==20 and sum(map(len,cycles.values()))==5434,'historical cycles')
    with gzip.open(SCHEDULE/'minutes.csv.gz','rt') as f:
        rows=list(csv.DictReader(f))
    result={scope:{} for scope in COUNTS}
    ensure(len(rows)==5805,'minute coverage')
    for row,segments in zip(rows,readgz(SCHEDULE/'decisions.json.gz'),strict=True):
        if not int(row['traded']):
            continue
        idx=int(row['index'])
        t,stop=ns(row['end']),ns(row['until'])
        ensure(t%MIN==0 and t<stop<=t+MIN and t==segments[0]['From'] and stop==segments[-1]['To'],'minute interval')
        ensure((idx,t) not in result['all'],'duplicate minute')
        result['all'][idx,t]=(t,t)
        for scope,field in [('overlap','eligibleCycle'),('inside','contained')]:
            span=intersection(t,stop,segments,cycles[idx],scope=='inside')
            ensure(int(span is not None)==int(row[field]),'eligibility disagrees')
            if span:
                result[scope][idx,t]=span
    ensure({k:len(v) for k,v in result.items()}==COUNTS,'scope')
    return result


def frames(times):
    for method,original,index,indices,batch in c.frames():
        if original!='full':
            continue
        for scope in COUNTS:
            selected=[(k,dict(b)) for k,b in zip(indices,batch,strict=True)
                      if (index,ns(b['At'])) in times[scope]]
            ensure(selected,'entire position missing')
            selected[0][1]['New']=True
            yield method,scope,index,[x[0] for x in selected],[x[1] for x in selected]


def capture(work,build):
    expected=readgz(c.DOC/'trace.json.gz')
    if build:
        exe,tests=c.build(work)
        ensure(tests==expected['tests']=={'rescue':22,'profitlock':2},'engine checks')
    else:
        exe=work/'decline'
    ensure(c.stage.digest(exe.read_bytes())==expected['program'],'unexpected r807 simulator')
    batches=list(frames(windows()))
    inputs=[p for *_,group in batches for p in group]
    answers=c.run(exe,inputs)
    ensure(c.run(exe,inputs)==answers,'unstable replay')
    cuts,previous,original=[],[],[]
    pos=0
    for method,scope,index,keys,seq in batches:
        n=max(1,len(seq)//2)
        cuts.append(seq[:n])
        previous.append(answers[pos:pos+n])
        if scope=='all':
            original.extend(answers[pos:pos+len(seq)])
        pos+=len(seq)
    ensure(c.run(exe,[p for seq in reversed(cuts) for p in seq])==
           [p for seq in reversed(previous) for p in seq],'future input changed a prior decision')
    archived=iter(expected['points'])
    reference=[]
    for method,scope,index,keys,seq in c.frames():
        block=[next(archived) for _ in seq]
        if scope=='full':
            reference.extend(block)
    ensure(next(archived,None) is None and original==reference and len(answers)==2*sum(COUNTS.values()),'old signal trace')
    raw=json.dumps(dict(program=expected['program'],protocol=PROTOCOL,points=answers),
                   sort_keys=True,separators=(',',':')).encode()
    print('Сверены наблюдения',len(answers),flush=True)
    return gzip.compress(raw,mtime=0)



def replay(t,seq,tape,points,spans,cut,rule,lag,clock,bid):
    tick=D(t['tick'])
    qty=t['qty']
    commands=[]
    resolved=0
    before=D(t['net'])
    net=before
    for k,p in points.items():
        kind=a['signal'](p,rule)
        if not kind:
            continue
        stamp=seq[k][0]
        close=ns(stamp)
        if close>=cut:
            break
        lo,hi=spans[t['index'],close]
        if lo>=cut:
            break
        decision={'bar':close,'first':lo,'last':min(hi,cut-1)}[clock]
        ensure(close<=decision<close+MIN and decision<cut,'order window')
        if decision<resolved:
            continue
        # Decisions may be after the close of the signal candle. The
        # opening print must not precede decision + execution latency.
        minute=target(decision,lag)
        ensure(minute-MIN<decision+lag*MIN<=minute,'execution precedes decision')
        resolved=minute+MIN
        limit=op.price(D(seq[k][2]),tick,bid)
        start=at(stamp)+((minute-close)//MIN)*a['M']
        bar=tape.get(start)
        px,vol='',''
        if resolved>cut:
            state='unfinished'
        elif start.date()!=at(stamp).date() or not bar:
            state='missing'
        else:
            px,vol=op.price(bar[0],tick,bid),bar[3]
            if px<limit:
                state='price' if vol>=qty*20 else 'both'
            else:
                state='possible' if vol>=qty*20 else 'volume'
            if state=='possible':
                net=op.check.net(t,px)
                ensure(net==(px*qty*1999-D(t['paid'])*2001)/2000,'commission mismatch')
        commands.append(dict(kind=kind,signal=stamp,offsetNs=decision-close,executionMinute=start.isoformat(),
                             limit=limit,price=px,volume=vol,state=state))
        if state=='possible':
            break
    filled=bool(commands and commands[-1]['state']=='possible')
    ensure(sum(o['state']=='possible' for o in commands)==int(filled),'duplicate sale')
    return commands,net


def csv_bytes(rows):
    f=io.StringIO()
    w=csv.DictWriter(f,fieldnames=list(rows[0]),lineterminator='\n')
    w.writeheader()
    w.writerows(rows)
    return f.getvalue().encode()


def analyze():
    stored=readgz(DOC/'points.json.gz')
    ensure(stored['program']==readgz(c.DOC/'trace.json.gz')['program'] and stored['protocol']==PROTOCOL,'program')
    times=windows()
    trades,bars,clocks=c.inputs()
    fills=op.read(EV/'protection-fills-2026-12-20/fills.json')['rows']
    tapes={t['index']:op.tape(t,seq) for t,seq in zip(trades,bars,strict=True)}
    prices={(t['index'],b):op.evaluate(t,seq,tapes[t['index']],b,cl)[2] for b in (False,True)
            for t,seq,cl in zip(trades,bars,clocks,strict=True)}
    ref={}
    with (c.DOC/'positions.csv').open() as file:
        for r in csv.DictReader(file):
            if r['scope']=='full' and r['retry']=='True':
                ref[int(r['index']),r['method'],r['rule'],int(r['delay'])]=r
    ensure(len(ref)==240,'reference grid')
    stream=iter(stored['points'])
    rows,orders=[],[]
    batches=defaultdict(list)
    for method,scope,index,keys,observed in frames(times):
        t,seq=trades[index-1],bars[index-1]
        bid=method=='bid'
        candidate=fills[index-1]['sale']['candidate']
        cut=ns(candidate)
        ensure(t['index']==fills[index-1]['index']==index and ns(t['opened'])<cut<=ns(t['closed']),'exit cutoff')
        points={k:next(stream) for k in keys}
        a['path'](t,seq,points,bid)
        for rule in a['RULES']:
            for lag in op.DELAYS:
                reference=a['run_one'](t,seq,tapes[index],at(candidate),prices[index,bid],points,method,rule,lag,True)
                for clock in (('bar',) if scope=='all' else ('bar','first','last')):
                    cmds,net=replay(t,seq,tapes[index],points,times[scope],cut,rule,lag,clock,bid)
                    if clock=='bar':
                        ensure(net==reference['net'] and [(r['signal'],r['state']) for r in cmds]==
                               [(r['time'],r['state']) for r in reference['trials']],'earlier order model')
                    if scope=='all':
                        old=ref[index,method,rule,lag]
                        ensure(D(old['net'])==net and int(old['attempts'])==len(cmds),'archived sales')
                    labels=dict(method=method,scope=scope,clock=clock,rule=rule,delay=lag)
                    entry=dict(labels,index=index,ticker=t['ticker'],opened=t['opened'])
                    done=cmds[-1] if cmds and cmds[-1]['state']=='possible' else {}
                    actual=D(t['net'])
                    row=dict(entry,actual=actual,net=net,delta=net-actual,attempts=len(cmds),filled=int(bool(done)),
                             first=cmds[0]['signal'] if cmds else '',executed=done.get('executionMinute',''))
                    rows.append(row)
                    orders.extend(dict(entry,attempt=i,**v) for i,v in enumerate(cmds,1))
                    batches[tuple(labels.items())].append(row)
    ensure(next(stream,None) is None and len(rows)==1680 and len(batches)==84,'incomplete matrix')
    summary=[]
    for fields,group in batches.items():
        meta=dict(fields)
        ensure(len(group)==20 and sum(r['actual'] for r in group)==D('-3087.036175'),'cohort')
        losses=[r for r in group if r['actual']<0]
        ensure(len(losses)==12,'losses')
        total=sum(r['net'] for r in group)
        row=dict(meta,attempts=sum(r['attempts'] for r in group),filled=sum(r['filled'] for r in group),
                 losingWithAttempt=sum(r['attempts']>0 for r in losses),losingFilled=sum(r['filled'] for r in losses),
                 improved=sum(r['delta']>0 for r in losses),worse=sum(r['delta']<0 for r in losses),
                 newLosses=sum(r['actual']>0>r['net'] for r in group),
                 changeOnLosses=sum(r['delta'] for r in losses),
                 changeOnOther=sum(r['delta'] for r in group if r['actual']>=0),net=total)
        ensure(total==D('-3087.036175')+row['changeOnLosses']+row['changeOnOther'],'partition')
        summary.append(row)
        if meta['rule']=='Current' and meta['method']=='last':
            print(meta['scope'],meta['clock'],meta['delay'],row['attempts'],row['losingFilled'],total)
    return {k+'.csv':csv_bytes(v) for k,v in [('cases',summary),('positions',rows),('orders',orders)]}


def persist(file,body,save):
    path=DOC/file
    if save:
        with path.open('xb') as f:
            f.write(body)
    else:
        ensure(path.read_bytes()==body,'different '+file)


if __name__=='__main__':
    ensure(__debug__ and sha256((DOC/'PROTOCOL.md').read_bytes()).hexdigest()==PROTOCOL,'protocol')
    args=sys.argv[1:]
    ensure(args in ([],['capture'],['save'],['check'],['full']),'arguments')
    if args in (['capture'],['full']):
        work=Path(os.environ['TT_BUILD_DIR'])
        ensure(work.is_absolute() and work.name.startswith('build-') and
               Path(os.environ['GOCACHE'])==work/'cache','use clean_build.py')
        persist('points.json.gz',capture(work,args==['full']),args==['capture'])
    if args!=['capture']:
        for file,body in analyze().items():
            if args!=['check']:
                persist(file,body,args==['save'])
