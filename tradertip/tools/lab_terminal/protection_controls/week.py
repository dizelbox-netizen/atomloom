"""Match actual parameter snapshots to the frozen week's decision records. Read-only."""
from collections import Counter
from datetime import timedelta
from hashlib import sha256
from pathlib import Path
import json
import sys

HERE=Path(__file__).resolve().parent
sys.path.insert(0,str(HERE.parent/'proactive_week'))
from decisions import frames, at, ensure, DATA, RELEASE, START, CUT, write


def unique(pairs):
    result={}
    for k,v in pairs:
        ensure(k not in result,'ambiguous record')
        result[k]=v
    return result


def profiles(wanted):
    roots=list(RELEASE.glob('session-*/decisions/parameter-profiles.jsonl'))
    parts=list(RELEASE.glob('session-*/decisions/segments/2026-12-*/[0-9]*/parameter-profiles.jsonl'))
    found={}
    for f in sorted(roots+parts):
        ensure(f.resolve()==f and f.is_file(),'profile link')
        if f.stat().st_mtime<START.timestamp()-86400: continue
        session=code=None
        sequence=0
        digest=''
        with f.open('rb') as stream:
            length=f.stat().st_size
            while stream.tell()<length:
                line=stream.readline(32<<20)
                if not line.endswith(b'\n'):
                    ensure(stream.tell()>=length,'profile exceeds limit')
                    break
                r=json.loads(line,object_pairs_hook=unique)
                stamp=at(r['at'])
                if stamp>CUT: break
                if session is None: session,code=r['session'],r['codeID']
                sequence+=1
                ensure((r['session'],r['codeID'],r['sequence'],r['previous'])==(session,code,sequence,digest),'profile chain gap')
                digest=r['digest']
                marker=b'"digest":"'+digest.encode()+b'"'
                ensure(len(digest)==64 and line.count(marker)==1 and
                       sha256(line.strip().replace(marker,b'"digest":""')).hexdigest()==digest,'profile digest')
                key=session,r['cycle']
                if key not in wanted: continue
                event=wanted[key]
                ensure(event['at']==stamp and event['code']==code and event['digest']==r['decisionDigest'],'unmatched decision')
                ensure(key not in found or found[key][0]==digest,'two parameter sources')
                issue=r.get('issue','')
                ensure(issue in ('','parameter_capture_unavailable','ai2_capture_unavailable',
                                 'ai_recommendation_capture_unavailable','forecast_capture_unavailable',
                                 'decision_capture_unavailable'),'unknown profile issue')
                manual=None
                if r.get('profile'):
                    ensure(sha256(r['profile'].encode()).hexdigest()==r['profileID'],'profile hash mismatch')
                    profile=json.loads(r['profile'],object_pairs_hook=unique)
                    configuration=[c for c in profile['components'] if c['name']=='configuration']
                    ensure(len(configuration)==1 and configuration[0]['state']=='CAPTURED','configuration not captured')
                    settings=json.loads(configuration[0]['artifact'],object_pairs_hook=unique)
                    manual=settings['ownerControls']['manual']
                    ensure(type(manual) is bool,'unknown owner mode')
                else:
                    ensure(issue and not r.get('profileID'),'incomplete configuration link')
                found[key]=digest,manual,issue
    ensure(set(found)==set(wanted),'missing parameter record')
    return {k:m for k,(_,m,_) in found.items()},dict(sorted(Counter(i for _,_,i in found.values() if i).items()))


def measure():
    rows=json.loads((DATA/'trades.json').read_bytes())['cases']
    evidence=json.loads((DATA/'decisions.json').read_bytes())
    periods=[(at(r['decision']),at(r['opened']),at(r['closed']),r['ticker'],r['qty']) for r in rows]
    ensure(len(rows)==len(evidence)==20,'wrong cohort')
    wanted,seen,changes,ids={},set(),[],set()
    ends,heads={},{}
    events=('decision','after_rebalance','execution_candidates','cycle_end')
    windows=[[] for _ in rows]
    for stamp,x in frames():
        if x['Digest'] in seen: continue
        seen.add(x['Digest'])
        session=x['Session']
        if session in heads:
            seq,prior=heads[session]
            ensure(x['Sequence']==seq+1 and x['Previous']==prior,'ambiguous decision chain')
        heads[session]=(x['Sequence'],x['Digest'])
        key=session,x['Cycle']
        if x['Stage']=='execution_control':
            c=x['ExecutionControl']
            ensure(c['ID'] not in ids and c['Version']==1 and not x['Cycle'] and x['ActionIndex']==-1 and
                   not x.get('Actions') and not x.get('Envelope') and c['Outcome']==x['Outcome']=='applied' and
                   c['Requested']==c['Observed'] and c['Observed'] in ('manual','auto') and c['Checkpoint']=='committed','unexpected mode command')
            ids.add(c['ID'])
            changes.append((stamp,session,x['Sequence'],c['Observed']))
        if x['Stage']=='decision':
            ensure(key not in wanted,'reused decision')
            envelope=x['Envelope']
            config=envelope['Input']['Config']
            pos=envelope['Input']['State']['Positions'] or {}
            selected=[]
            for n,(decision,start,end,ticker,qty) in enumerate(periods):
                if stamp==decision: selected.append((n,'entry'))
                if start<=stamp<=end and pos.get(ticker,0)>0:
                    ensure(pos[ticker]==qty,'changed position')
                    selected.append((n,'held'))
            wanted[key]=dict(at=stamp,code=x['CodeID'],seq=x['Sequence'],digest=envelope['Digest'],
                             startup=config['Manual'],selected=selected,times=[stamp],sells=[])
        elif key in wanted and wanted[key]['selected'] and x['Stage'] in events:
            v=wanted[key]
            times=v['times']
            ensure(len(times)<len(events) and events[len(times)]==x['Stage'] and times[-1]<=stamp,'cycle stage order')
            times.append(stamp)
            if x['Stage']=='execution_candidates':
                ensure('LabProtection' not in x,'direct evidence now available')
                v['sells']=[a['Ticker'] for a in x['Actions'] or [] if not a['IsBuy'] and not a['Short']]
        if x['Stage']=='cycle_end' and key in wanted:
            ensure(key not in ends and stamp>=wanted[key]['at'],'bad cycle end')
            ends[key]=stamp
    modes,issues=profiles(wanted)
    controls=[]
    for stamp,session,seq,mode in sorted(changes):
        held=[i+1 for i,(d,s,z,*_) in enumerate(periods) if d<=stamp<=z]
        controls.append(dict(at=stamp.isoformat(),mode=mode,cases=held))
    totals=Counter()
    coverage=[Counter() for _ in rows]
    for k,v in wanted.items():
        mode=modes.get(k)
        label='unavailable' if mode is None else 'manual' if mode else 'auto'
        totals[label]+=1
        totals['different']+=int(mode is not None and mode!=v['startup'])
        prior=[c for c in changes if c[1]==k[0] and c[2]<v['seq']]
        if prior and mode is not None:
            totals['afterCommand']+=1
            totals['commandMismatch']+=int((max(prior,key=lambda e:e[2])[3]=='manual')!=mode)
        for i,kind in v['selected']:
            ensure(k in ends and len(v['times'])==4,'open cycle')
            c=coverage[i]
            c[kind]+=1
            c[kind+'_'+label]+=1
            if kind=='held':
                windows[i].append((*v['times'],label))
                if rows[i]['ticker'] in v['sells']:
                    c['sell_'+label]+=1
                c['mismatch']+=int(mode is not None and mode!=v['startup'])
                c['controlDuringCycle']+=int(any(v['at']<=t<=ends[k] for t,*_ in changes))
    cases=[]
    for row,c,old in zip(rows,coverage,evidence,strict=True):
        ensure(c['held']==old['decisions'],'unexpected holding coverage')
        cases.append(dict(index=row['index'],ticker=row['ticker'],number=row['number'],net=row['net'],
                          entryDecisions=c['entry'],entryAuto=c['entry_auto'],entryManual=c['entry_manual'],
                          decisions=c['held'],auto=c['held_auto'],manual=c['held_manual'],missing=c['held_unavailable'],
                          changedFromStartup=c['mismatch'],controlDuringCycle=c['controlDuringCycle']))
    minutes=json.loads((DATA/'minutes.json').read_bytes())
    folder=DATA.parent
    clocks=json.loads((folder/'protection-coverage-2026-12-20/intervals.json').read_bytes())['rows']
    addition=json.loads((folder/'protection-opportunity-2026-12-20/addition.json').read_bytes())
    clocks[-1]=addition['clock']
    minutes[-1].extend(addition['extra'])
    details=[]
    for case,seq,clock,obs,period,c in zip(cases,minutes,clocks,windows,periods,coverage,strict=True):
        ensure(case['index']==clock['index'] and len(seq)==clock['minutes'] and len(obs)==clock['cycles'],'different cohorts')
        obs.sort()
        other=[dict(mode=mode,decision=d.isoformat(),rebalance=p.isoformat(),candidate=q.isoformat(),end=z.isoformat())
               for d,p,q,z,mode in obs if mode!='auto']
        possible,covered,unusual=[],[],[]
        for j,b in enumerate(seq):
            minute=at(b[0])
            until=min(period[2],minute+timedelta(minutes=1))
            labels=sorted({m for _,p,q,_,m in obs if p<until and q>=minute})
            if not labels: continue
            possible.append(j)
            if 'auto' in labels: covered.append(j)
            if labels!=['auto']: unusual.append(dict(bar=j,at=minute.isoformat(),modes=labels))
        ensure(possible==clock['overlap'],'changed minute windows')
        details.append(dict(index=case['index'],sellCandidates={m:c['sell_'+m] for m in ('auto','manual','unavailable')},
                            possible=len(possible),auto=len(covered),otherCycles=other,otherMinutes=unusual))
    return dict(windows=details,issues=issues,start=START.isoformat(),cut=CUT.isoformat(),decisions=len(wanted),matched=len(modes),
                totals=dict(sorted(totals.items())),controls=controls,cases=cases,executionAuthorized=False,validatedOOS=False)


if __name__=='__main__':
    stats=measure()
    write(Path(sys.argv[1]),stats)
    print('Решений',stats['decisions'],'профилей',stats['matched'],stats['totals'])
    print('Смен режима',len(stats['controls']),'из них в сделках',sum(bool(c['cases']) for c in stats['controls']))
    print({k:sum(r[k] for r in stats['cases']) for k in ('entryDecisions','entryAuto','entryManual','decisions','auto','manual','missing','changedFromStartup','controlDuringCycle')})
