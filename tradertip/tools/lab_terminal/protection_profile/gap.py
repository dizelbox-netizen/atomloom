"""Inspect continuity at the one unmatched minute in the five post-update losses."""
from datetime import timedelta
from pathlib import Path
from hashlib import sha256
import json
import sys
sys.path.insert(0,str(Path(__file__).resolve().parent.parent/'protection_controls'))
from week import DATA,RELEASE,at,frames,write,ensure


def measure():
    trade=json.loads((DATA/'trades.json').read_bytes())['cases'][17]
    ensure(trade['ticker']=='VKCO' and trade['index']==18,'cohort')
    minute=at('2026-12-19T13:57:00+03:00')
    start,end=minute-timedelta(minutes=1),minute+timedelta(minutes=2)
    bars=json.loads((DATA/'minutes.json').read_bytes())[17]
    j,=[i for i,b in enumerate(bars) if at(b[0])==minute]
    clock=json.loads((DATA.parent/'protection-coverage-2026-12-20/intervals.json').read_bytes())['rows'][17]
    ensure(set(range(len(bars)))-set(clock['overlap'])=={j},'unexpected windows')
    manifest=RELEASE/'dashboard-r807-source-files.json'
    ensure(manifest.resolve()==manifest,'source')
    source=sha256(manifest.read_bytes()).hexdigest()
    seen=set()
    rows=[]
    for t,x in frames():
        if x['Digest'] in seen:continue
        seen.add(x['Digest'])
        if x.get('RecordingGap'):
            g=x['RecordingGap']
            ensure(at(g['FirstAt'])>=end or at(g['LastAt'])<start,'reported gap')
        if not start<=t<end:continue
        ensure(x['CodeID']==source,'different executable')
        if x['Stage']=='decision':
            pos=x['Envelope']['Input']['State']['Positions'] or {}
            ensure(pos.get(trade['ticker'])==trade['qty'],'position changed')
        rows.append((t,x['Stage'],x['Session'],x['Sequence'],x['Previous'],x['Digest']))
    rows.sort()
    ensure(not any(minute<=t<minute+timedelta(minutes=1) for t,*_ in rows),'events in target minute')
    before=max(i for i,row in enumerate(rows) if row[0]<minute)
    t1,k1,s1,n1,_,h1=rows[before]
    t2,k2,s2,n2,h2,_=rows[before+1]
    ensure(s1==s2 and n1+1==n2 and h1==h2 and (k1,k2)==('cycle_end','decision'),'unlinked edges')
    return dict(index=18,ticker='VKCO',minute=minute.isoformat(),priorEnd=t1.isoformat(),nextDecision=t2.isoformat(),
                elapsedSeconds=(t2-t1).total_seconds(),sameSession=True,adjacentRecords=True,reportedRecordingGap=False,
                cause=None,executionAuthorized=False,validatedOOS=False)


if __name__=='__main__':
    data=measure()
    write(Path(sys.argv[1]),data)
    print(data['minute'],data['elapsedSeconds'])
