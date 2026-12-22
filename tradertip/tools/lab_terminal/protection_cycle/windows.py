"""Aggregate the two long within-session gaps. Never export broker/session identities."""
from pathlib import Path
from datetime import timedelta
import json
import sys
sys.path.insert(0,str(Path(__file__).resolve().parents[1]/'proactive_week'))
from decisions import frames, at, ensure, DATA, write

WINDOWS = [
    (2,'2026-12-15T09:44:20+03:00','2026-12-15T10:02:47+03:00'),
    (17,'2026-12-18T18:54:50+03:00','2026-12-18T20:05:52+03:00'),
]


def collect():
    cohorts = json.loads((DATA/'trades.json').read_bytes())['cases']
    minutes = json.loads((DATA/'minutes.json').read_bytes())
    previous = json.loads((DATA/'decisions.json').read_bytes())
    borders = [(n,at(x),at(y)) for n,x,y in WINDOWS]
    series = {n:[] for n,_,_ in borders}
    for t,record in frames():
        for n,start,finish in borders:
            if start<=t<finish:
                series[n].append((t,record))

    def board(row):
        review = row['Envelope']['Input'].get('ReviewedSession')
        if not review:
            return None
        return {k:at(review[k]).isoformat() for k in ('ReviewedOpen','PhaseUntil','ValidUntil','ReceivedAt')}

    out = []
    for n,lower,upper in borders:
        position = cohorts[n-1]
        ticker = position['ticker']
        segment = series[n]
        left,right = [i for i,(_,r) in enumerate(segment) if r['Stage']=='decision']
        rows = segment[left:right+1]
        ensure(rows[0][0].replace(microsecond=0)==lower and
               rows[-1][0].replace(microsecond=0)+timedelta(seconds=1)==upper,'boundary changed')
        ensure([r['Stage'] for _,r in rows]==['decision','after_rebalance','execution_candidates','cycle_end','decision']
               and all(r['Previous']==p['Digest'] and r['Sequence']==p['Sequence']+1 and r['Session']==p['Session']
                       for (_,p),(_,r) in zip(rows,rows[1:])),'not adjacent')
        (before,x),(ended,_),(after,y)=rows[0],rows[-2],rows[-1]
        ensure(all(r['Envelope']['Input']['State']['Positions'].get(ticker)==position['qty'] for r in [x,y]),
               'unconfirmed holding')
        missing=[i for i,m in enumerate(minutes[n-1]) if before<at(m[0])<after.replace(second=0,microsecond=0)]
        ensure(missing and set(missing).issubset(previous[n-1]['withoutMatchingMinute']),'alignment')
        out.append(dict(index=n,ticker=ticker,prior=before.isoformat(),priorEnd=ended.isoformat(),next=after.isoformat(),
                        adjacent=True,minutesWithTrades=len(missing),first=minutes[n-1][missing[0]][0],
                        last=minutes[n-1][missing[-1]][0],boardBefore=board(x),boardAfter=board(y)))
    return out


if __name__=='__main__':
    write(Path(sys.argv[1]),collect())
