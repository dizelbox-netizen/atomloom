"""Reconcile every price with raw opens and reconstruct order lifetime with a pending queue."""
import csv
import gzip
import sys
from collections import defaultdict
from datetime import datetime,timedelta
from fractions import Fraction as F
from pathlib import Path

sys.path.insert(0,str(Path(__file__).resolve().parent))
import clocked as c

M=timedelta(minutes=1)


def quote(p,step,method):
    p=F(p)
    if method=='bid':
        p=(p*1999//(2000*step))*step
        return (p*1999//(2000*step))*step
    return (p*999//(1000*step))*step


def table(name):
    with (c.DOC/name).open() as f:
        return list(csv.DictReader(f))


def key(r):
    return r['method'],r['scope'],r['clock'],r['rule'],int(r['delay']),int(r['index'])


def check():
    if not __debug__:
        raise ValueError('enable assertions')
    trades,bars,_=c.c.inputs()
    fills=c.op.read(c.EV/'protection-fills-2026-12-20/fills.json')['rows']
    lookup=defaultdict(list)
    for record in table('orders.csv'):
        lookup[key(record)].append(record)
    with gzip.open(c.SCHEDULE/'minutes.csv.gz','rt') as f:
        valid={(int(v['index']),v['end']):v for v in csv.DictReader(f) if int(v['traded'])}
    cycles={x['index']:[(c.ns(a),c.ns(b)) for _,a,b in x['intervals']]
            for x in c.readgz(c.SCHEDULE/'cycles.json.gz')}
    windows=c.windows()
    points=iter(c.readgz(c.DOC/'points.json.gz')['points'])
    signals={}
    for method,scope,index,keys,_ in c.frames(windows):
        signals[method,scope,index]={bars[index-1][i][0]:next(points) for i in keys}
    assert next(points,None) is None
    raw={i:c.op.tape(x,y) for i,(x,y) in enumerate(zip(trades,bars,strict=True),1)}
    seen=set()
    for row in table('positions.csv'):
        identity=key(row)
        assert identity not in seen
        seen.add(identity)
        method,scope,clock,rule,delay,i=identity
        rows=iter(lookup.pop(identity,[]))
        t=trades[i-1]
        assert F(row['actual'])==F(t['net']) and row['ticker']==t['ticker']
        paid,step,n=F(t['paid']),F(t['tick']),t['qty']
        cutoff=c.ns(fills[i-1]['sale']['candidate'])
        expected=F(t['net'])
        count=0
        pending=None
        done=False
        def settle(order):
            nonlocal done,expected
            observed,start,limit=order
            close=datetime.fromisoformat(observed['signal'])
            assert start==datetime.fromisoformat(observed['executionMinute'])
            src=raw[i].get(start)
            if c.ns((start+M).isoformat())>cutoff:
                flag='unfinished'
            elif start.date()!=close.date() or not src:
                flag='missing'
            else:
                px=quote(src[0],step,method)
                assert px==F(observed['price']) and int(observed['volume'])==src[3]
                price_ok=px>=limit
                liquid=n<=src[3]//20
                flag={(True,True):'possible',(True,False):'volume',(False,True):'price',(False,False):'both'}[price_ok,liquid]
                if flag=='possible':
                    expected=(px*n*1999-paid*2001)/2000
                    done=True
            if flag in ('unfinished','missing'):
                assert observed['price']==observed['volume']==''
            assert flag==observed['state']
        for stamp,hi,close,volume in bars[i-1]:
            now=datetime.fromisoformat(stamp)
            if pending and pending[1]+M<=now:
                settle(pending)
                pending=None
            if done or c.ns(stamp)>=cutoff:
                break
            point=signals[method,scope,i].get(stamp)
            if pending or not point:
                continue
            if not point['Current'] and (rule=='Current' or not point[rule]):
                continue
            lo,hi=windows[scope][i,c.ns(stamp)]
            if lo>=cutoff:
                break
            record=next(rows)
            count+=1
            assert record['signal']==stamp and int(record['attempt'])==count
            assert record['kind']==(point['Current'] or rule)
            offset=int(record['offsetNs'])
            if clock=='bar':
                assert offset==0
            else:
                now_ns=c.ns(stamp)+offset
                assert now_ns==(lo if clock=='first' else min(hi,cutoff-1))
                assert int(valid[i,stamp]['eligibleCycle']) and any(a<=now_ns<=b for a,b in cycles[i])
            limit=quote(close,step,method)
            assert limit==F(record['limit'])
            # An exact minute boundary leaves the current future open usable.
            # Any positive fraction of a minute moves that open to the next one.
            pending=record,now+M*(delay+int(offset>0)),limit
        if pending:
            settle(pending)
        assert next(rows,None) is None and int(row['attempts'])==count and int(row['filled'])==int(done)
        assert expected==F(row['net']) and F(row['delta'])==expected-F(t['net'])
    assert not lookup and len(seen)==1680
    print('Независимо проверены ордера, цены, оборот и денежные итоги 1 680 строк.')


if __name__=='__main__':
    check()
