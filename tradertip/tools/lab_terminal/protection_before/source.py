"""Read only the M5 receipt chains selected by the settled decision references."""
from collections import defaultdict
from decimal import Decimal as D
from hashlib import sha256
from pathlib import Path
import json
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0,str(HERE))
from entries import proof, WEEK, DOC, table, ensure
sys.path.insert(0,str(HERE.parent/'protection_receipts'))
from receipts import LAB, MIN, ns, frame, apply_patch, checked, SCHEMA, stamp


def chain(stream, offsets, limit, start, ident, ticker):
    stack = []
    while True:
        ensure(start in offsets and len(stack)<=32, 'missing receipt boundary')
        stream.seek(start)
        digest,raw = frame(stream,limit)
        ensure(digest==offsets[start],'changed frame')
        doc = json.loads(raw,parse_float=D)
        h = doc['Header']
        ensure(doc['ID']==ident and doc['Schema']==SCHEMA and h['Ticker']==ticker and
               h['IntervalMinutes']==5 and h['Environment']=='SANDBOX' and
               not h['ExecutionAuthorized'] and not h['LiveAuthorized'], 'wrong M5 base')
        pair = h['CodeID'],h['PolicyID']
        if stack:
            newer = stack[-1]
            ensure(pair==(newer['Header']['CodeID'],newer['Header']['PolicyID']) and
                   doc['Depth']+1 == newer['Depth'], 'wrong delta sequence')
        stack.append(doc)
        if doc['BaseOffset']<0:
            ensure(not doc['BaseID'] and doc['Depth']==0, 'wrong origin')
            break
        ensure(doc['BaseOffset'] < start, 'forward delta')
        start,ident = doc['BaseOffset'],doc['BaseID']
    bars = []
    for x in reversed(stack):
        bars = apply_patch(bars,x['Canonical'])
    return stack[0]['Header'], bars


def measure(index, d, h, bars):
    m=d['market']
    end=ns(m['barBegin'])+5*MIN
    ensure(h['Status']=='NORMALIZED' and ns(h['ReceivedAt']) == ns(m['observedAt']) and
           end<=ns(h['Through'])<=ns(h['ReceivedAt'])<=ns(d['at']) and
           ns(h['RequestedAt'])<=ns(h['ReceivedAt']), 'bad chronology')
    eligible = [b for b in bars if ns(b['Begin'])+5*MIN<=ns(h['Through'])]
    seq = eligible[-20:]
    ensure(len(seq)==20 and ns(seq[-1]['Begin'])+5*MIN==end, 'missing last close')
    total=0.
    prev=None
    for b in seq:
        t=ns(b['Begin'])
        ensure(t%(5*MIN)==0 and (prev is None or t>prev) and b['Volume']>=0 and
               0<b['Low']<=min(b['Open'],b['Close'])<=max(b['Open'],b['Close'])<=b['High'],'bad candle')
        prev=t
        total+=float(b['Close'])
    average=total/20
    last=float(seq[-1]['Close'])
    ensure(last==d['referencePrice'] and (last>average)==d['trendOK'],'recorded trend differs')
    return dict(index=index,ticker=h['Ticker'],first=stamp(ns(seq[0]['Begin']))[:19],end=stamp(end)[:19],
                received=stamp(ns(h['ReceivedAt'])),last=last,average=format(average,'.10f'),
                deviationPct=format((last/average-1)*100,'.6f'),trendOK=int(last>average),
                zeroVolume=sum(b['Volume']==0 for b in seq),otherRows=len(bars)-len(eligible))


def scan(day, targets):
    directory=LAB/'closed-candles/receipts'/day
    pointer=checked(directory/'head.json')
    head=json.loads(pointer.read_bytes())
    path=checked(directory/'receipts.log')
    limit=head['Offset']
    ensure(head['Schema']==SCHEMA and path.stat().st_size==limit,'not sealed')
    digest=bytes(32)
    offsets,found={},{}
    keys={k.encode():k for k in targets}
    with path.open('rb') as stream:
        for _ in range(head['Records']):
            start=stream.tell()
            current,raw=frame(stream,limit)
            digest=sha256(digest+current).digest()
            offsets[start]=current
            if any(key in raw for key in keys):
                key=json.loads(raw)['ID']
                if key in targets:
                    ensure(key not in found,'duplicate record')
                    found[key]=start
        ensure(stream.tell()==limit and digest.hex()==head['Chain'] and found.keys()==targets.keys(),'chain or targets')
        records=[]
        for key,start in found.items():
            i,d=targets[key]
            h,bars=chain(stream,offsets,limit,start,key,d['ticker'])
            records.append(measure(i,d,h,bars))
    ensure(json.loads(pointer.read_bytes())==head and path.stat().st_size==limit, 'head changed')
    print(day,len(records),'из',len(offsets),flush=True)
    return records


def capture():
    _,_,pairs=proof['fetch'](json.loads((WEEK/'trades.json').read_bytes()))
    targets=defaultdict(dict)
    for i,p in enumerate(pairs,1):
        d=p['trade']['entryDecision']
        targets[stamp(ns(d['at']))[:10]][d['market']['volumeReceiptID']]=(i,d)
    rows=[x for day,wanted in targets.items() for x in scan(day,wanted)]
    rows.sort(key=lambda r:r['index'])
    ensure([r['index'] for r in rows]==list(range(1,21)),'cohort')
    return table(rows)


if __name__=='__main__':
    ensure(sys.argv[1:] in ([],['--save']),'usage')
    data=capture()
    path=DOC/'prices.csv'
    if sys.argv[1:]:
        with path.open('xb') as out:
            out.write(data)
    else:
        ensure(path.read_bytes()==data,'different moving averages')
