"""Reconcile the frozen week's decisions, capture errors and unmatched sidecar tail."""
from collections import Counter, defaultdict
from datetime import timedelta
from hashlib import sha256
from pathlib import Path
import json
import sys
from unittest.mock import patch

HERE=Path(__file__).resolve().parent
sys.path.insert(0,str(HERE.parent/'protection_controls'))
import week
from week import ensure, at, DATA, RELEASE, write, START, CUT

PREV=DATA.parent/'protection-controls-2026-12-20'


def study():
    versions={}
    for f in RELEASE.glob('dashboard-r[0-9][0-9][0-9]-source-files.json'):
        ensure(f.resolve()==f and f.is_file(),'invalid source manifest path')
        versions[sha256(f.read_bytes()).hexdigest()]=int(f.name.split('-')[1][1:])
    trades=json.loads((DATA/'trades.json').read_bytes())['cases']
    bars=json.loads((DATA/'minutes.json').read_bytes())
    times=json.loads((DATA.parent/'protection-coverage-2026-12-20/intervals.json').read_bytes())['rows']
    extra=json.loads((DATA.parent/'protection-opportunity-2026-12-20/addition.json').read_bytes())
    times[-1]=extra['clock']
    bars[-1].extend(extra['extra'])
    # Only retain stage timings and closed categories. The existing reader
    # validates sequence, event and profile digests before we use any results.
    frames,unique=week.frames,week.unique
    cycles=defaultdict(list)
    tail={}
    rows={}
    seen=set()
    def events():
        for stamp,x in frames():
            yield stamp,x
            if x['Digest'] in seen: continue
            seen.add(x['Digest'])
            key=x['Session'],x['Cycle']
            tail[key[0]]=stamp,x['Stage']
            if x['Cycle']:
                actions=x.get('Actions') or []
                cycles[key].append((x['Stage'],stamp,x['CodeID'],len(actions)))
    def profile(pairs):
        r=unique(pairs)
        if not all(k in r for k in ('session','cycle','codeID','digest','decisionDigest','sequence','at')):return r
        stamp=at(r['at'])
        if not START<=stamp<=CUT:return r
        key=r['session'],r['cycle']
        obs=json.loads(r['adaptiveObservation'],object_pairs_hook=unique) if r.get('adaptiveObservation') else {}
        info=dict(at=stamp,code=r['codeID'],digest=r['digest'],profile=bool(r.get('profile')),linked=bool(r['decisionDigest']),
                  issue=r.get('issue',''),experience=bool(r.get('experienceObservation')),
                  adaptive=obs.get('Mode')=='CAPTURED' and not obs.get('Issue'),snapshot=bool(r.get('proactiveBeforeGzip')))
        ensure(key not in rows or rows[key]==info,'duplicate profile')
        rows[key]=info
        return r
    with patch.object(week,'frames',events),patch.object(week,'unique',profile):
        previous=week.measure()
    ensure(previous==json.loads((PREV/'week.json').read_bytes()),'different week')
    stats=defaultdict(Counter)
    missing=[]
    others=[]
    groups=Counter()
    for key,v in sorted(rows.items(),key=lambda x:x[1]['at']):
        t,code=v['at'],v['code']
        revision=versions[code]
        events=cycles.get(key,[])
        if events:
            stage,stamp,identifier,_=events[0]
            ensure(t==stamp and code==identifier and stage in ('decision','capture_error'),'foreign cycle')
        else:
            stage='unmatched'
        counts=stats[revision]
        counts[stage]+=1
        active=[i+1 for i,r in enumerate(trades) if at(r['opened'])<=t<=at(r['closed'])]
        ensure(len(active)<=1,'ambiguous exposure')
        if stage=='decision':
            ensure(v['linked'],'unlinked decision')
            if v['issue']:
                ensure(not v['profile'] and v['issue']=='parameter_capture_unavailable' and len(active)==1,'unexpected gap')
                counts['missing']+=1
                groups[revision,active[0]]+=1
                missing.append((revision,t,v['experience'],v['adaptive'],v['snapshot']))
            else:
                ensure(v['profile'],'empty profile')
            continue
        ensure(len(active)==1,'missing active case')
        index=active[0]
        trade=trades[index-1]
        record=dict(index=index,ticker=trade['ticker'],strategy=trade['number'],revision=revision,at=t.isoformat(),stage=stage)
        if stage=='capture_error':
            ensure(not v['linked'] and [x[0] for x in events]==['capture_error','after_rebalance','execution_candidates','cycle_end']
                   and all(a[1]<=b[1] for a,b in zip(events,events[1:])),'unexpected capture error sequence')
            p,q=events[1][1],events[2][1]
            overlap=[i for i,b in enumerate(bars[index-1]) if p<min(at(trade['closed']),at(b[0])+timedelta(minutes=1)) and q>=at(b[0])]
            ensure(len(overlap)==1 and overlap[0] not in times[index-1]['overlap'],'repeated minute')
            record.update(rebalance=p.isoformat(),candidate=q.isoformat(),end=events[-1][1].isoformat(),
                          actions=events[2][3],bar=overlap[0],minute=bars[index-1][overlap[0]][0])
        else:
            prior,kind=tail[key[0]]
            ensure(prior<t and kind=='cycle_end' and v['linked'] and v['profile'] and not v['issue'],'unexpected tail')
            ensure(all(at(b[0])!=t.replace(second=0,microsecond=0) for b in bars[index-1]),'orphan on traded bar')
            record.update(priorEnd=prior.isoformat(),bar=None)
        others.append(record)
    ensure(all(k in rows for k,a in cycles.items() if a[0][0] in ('decision','capture_error')),'missing sidecar')
    ensure(sum(c['decision'] for c in stats.values())==previous['decisions'] and
           len(missing)==previous['issues']['parameter_capture_unavailable'],'changed membership')
    blocks=[]
    for (revision,index),count in sorted(groups.items()):
        subset=[m for m in missing if m[0]==revision]
        ensure(len(subset)==count,'ambiguous revision')
        blocks.append(dict(revision=revision,index=index,count=count,first=subset[0][1].isoformat(),last=subset[-1][1].isoformat(),
                           experience=sum(x[2] for x in subset),adaptiveWithoutIssue=sum(x[3] for x in subset),
                           proactiveBefore=sum(x[4] for x in subset)))
    return dict(records=len(rows),decisions=previous['decisions'],missing=len(missing),byVersion=[
        dict(revision=v,source=next(k for k,n in versions.items() if n==v),**dict(sorted(c.items()))) for v,c in sorted(stats.items())],
        blocks=blocks,extra=others,executionAuthorized=False,validatedOOS=False)


if __name__=='__main__':
    data=study()
    write(Path(sys.argv[1]),data)
    print('Сверены',data['records'],'записей, профилей нет у',data['missing'],'решений.')
    print([(r['revision'],r['index'],r['count']) for r in data['blocks']])
    print([(r['stage'],r['index'],r.get('actions')) for r in data['extra']])
