"""Count historical timing opportunities without assuming what an unobserved response would contain."""
from collections import Counter, defaultdict
import csv
import gzip
from pathlib import Path
import sys

HERE=Path(__file__).resolve().parent
sys.path.insert(0,str(HERE.parent/'protection_receipts'))
from receipts import CAL, DOC as PRIOR, MIN, SEC, SUMMARY, clock, encode, ensure, ns, stamp

DOC=PRIOR.parent/'protection-empty-2026-12-21'


def estimate():
    raw=clock['readgz'](PRIOR/'receipts.json.gz')['receipts']
    positions=clock['readgz'](SUMMARY)['positions']
    cycles={p['index']:p['cycles'] for p in positions}
    groups=defaultdict(list)
    for i,t,a,b,status,price in raw:
        groups[i,t].append((a,b,status))
    with gzip.open(CAL/'minutes.csv.gz','rt') as file:
        history=list(csv.DictReader(file))
    timeline=clock['readgz'](CAL/'decisions.json.gz')
    result=[]
    for row,segments in zip(history,timeline,strict=True):
        i,t=int(row['index']),ns(row['end'])
        entries=sorted(groups.get((i,t),[]))
        if not entries or entries[0][2]!='EMPTY':
            continue
        ensure(len(entries)<=2 and t<=entries[0][0]<=entries[0][1]<t+MIN,'bad first response')
        a,b,_=entries[0]
        wake=t+38*SEC
        close=t+MIN
        history_for_position=cycles[i]
        matches=[v for v in history_for_position if v['after_rebalance']<=a<=b<=v['execution_candidates']]
        ensure(len(matches)==1,'missing cycle for response')
        v=matches[0]
        schedule=[s for s in segments if s['State']=='eligible']
        ready=max((min(s['To']-1,v['execution_candidates'])-max(s['From'],b) for s in schedule),default=-1)>=0
        retry=any(s['From']<=wake<s['To'] for s in schedule)
        # Starts of the historical loop were not retained. The last account read
        # is only an upper bound. Reject a second documented read in the window.
        if len(entries)>1:
            reason='already_repeated'
        elif v['issue']=='decision_capture_unavailable' or not v['persisted']:
            reason='missing_trace'
        elif v.get('order'):
            reason='sale'
        elif v['read']<t or v['read']%(5*MIN)<=2*MIN:
            reason='outside_protection'
        elif v['cycle_end']>=wake:
            reason='late'
        elif not ready or not retry:
            reason='calendar'
        elif ns(row['until'])<close:
            reason='closed'
        elif any(x is not v and v['cycle_end']<=x.get('read',x['decision'])<close for x in history_for_position):
            reason='other_read'
        else:
            reason='time_possible'
        again=entries[1] if len(entries)==2 else None
        result.append(dict(index=i,ticker=row['ticker'],minute=stamp(t)[:19],traded=int(row['traded']),
                       firstMs=(a-t)//1_000_000,endMs=(v['cycle_end']-t)//1_000_000,reason=reason,
                       another=again[2] if again else '',gapUs=(again[0]-a)//1000 if again else ''))
    ensure(len(result)==1005 and sum(r['traded'] for r in result)==556,'cohort')
    counts=Counter(r['reason'] for r in result)
    traded=Counter(r['reason'] for r in result if r['traded'])
    possible=[r for r in result if r['reason']=='time_possible' and r['traded']]
    repeated=[r for r in result if r['another']]
    ensure(len(repeated)==7 and all(int(r['minute'][14:16])%5==1 for r in repeated),'retry window')
    return result,dict(all=dict(counts),traded=dict(traded),withTradeByIndex=dict(Counter(r['index'] for r in possible)),
                       trueResponseAt38=None,previouslyRepeated=len(repeated),
                       previouslyRecovered=sum(r['another']=='NORMALIZED' for r in repeated))


if __name__=='__main__':
    ensure(sys.argv[1:] in ([],['--save']),'usage')
    rows,counts=estimate()
    print(counts)
    for filename,raw in [('windows.csv',clock['csv_bytes'](rows)),('estimate.json',encode(counts))]:
        if sys.argv[1:]:
            with (DOC/filename).open('xb') as out:
                out.write(raw)
        else:
            ensure((DOC/filename).read_bytes()==raw,'historical timing disagreement')
