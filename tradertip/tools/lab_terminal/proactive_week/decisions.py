"""Read decision journals and their daily segments without exposing identities."""
from collections import Counter
import json
from hashlib import sha256
from pathlib import Path
import sys
from datetime import timedelta
sys.path.insert(0,str(Path(__file__).resolve().parent))
from weekly_capture import at, ensure, RELEASE, DATA, write, START, CUT, TICK, D


def frames():
    roots=list(RELEASE.glob('session-*/decisions/events.jsonl'))
    shards=list(RELEASE.glob('session-*/decisions/segments/2026-12-*/[0-9]*/events.jsonl'))
    for f in sorted(roots+shards):
        ensure(f.resolve()==f and f.is_file(),'untrusted path')
        if f.stat().st_mtime < START.timestamp()-86400: continue
        last=None
        with f.open('rb') as stream:
            length=f.stat().st_size
            while stream.tell()<length:
                line=stream.readline()
                if not line.endswith(b'\n'):break
                x=json.loads(line)
                t=at(x['At'])
                if t>CUT: break
                if last: ensure(x['Previous']==last,'gap in journal hash chain')
                last=x['Digest']
                marker=b'"Digest":"'+last.encode()+b'"'
                ensure(len(last)==64 and line.count(marker)==1 and
                       sha256(line.strip().replace(marker,b'"Digest":""')).hexdigest()==last,'record digest')
                if t>=START:
                    yield t,x


def review(rows):
    bounds=[(at(r['opened']),at(r['closed'])) for r in rows]
    counts=[dict(times=[],attempts=[],configs=Counter(),decisions=0,formulaExits=0,withQuote=0,
                 reportedPrice=0,protectiveCandidates=0,recordingGaps=0) for r in rows]
    seen=set()
    for t,x in frames():
        if x['Digest'] in seen:continue
        seen.add(x['Digest'])
        for r,case,(start,end) in zip(rows,counts,bounds,strict=True):
            if x.get('RecordingGap') and at(x['RecordingGap']['FirstAt'])<=end and at(x['RecordingGap']['LastAt'])>=start:
                case['recordingGaps']+=1
            if t<start or t>end+timedelta(seconds=20):continue
            symbol=r['ticker']
            if x['Stage']=='decision' and t<=end:
                inp=x['Envelope']['Input']
                if (inp['State']['Positions'] or {}).get(symbol,0)<=0:continue
                cfg=inp['Config']
                ensure(cfg.get('PanicStopPct')==.02 and cfg.get('Manual') is False,'configuration changed')
                key='flagOn' if cfg.get('SandboxLabProfitLock') else 'flagOffOrAbsent'
                case['configs'][key]+=1
                case['decisions']+=1
                case['times'].append(t.replace(second=0,microsecond=0))
                q=next((a['Fields'] for a in inp['Quotes'] or [] if a['Fields']['Ticker']==symbol),None)
                if q:
                    case['withQuote']+=1
                    case['formulaExits']+=bool(q.get('FormulaExit'))
                    case['reportedPrice']+=bool(q.get('PositionRiskPrice'))
                i=(inp.get('Instruments') or {}).get(symbol)
                if i and i.get('Tick'):
                    ensure(D(str(i['Tick']))==TICK[symbol],'tick changed')
            if x['Stage'] not in ('execution_candidates','execution_outcome'):continue
            for a in x['Actions'] or []:
                if a['Ticker']!=symbol or a['IsBuy'] or a['Short']:continue
                reason=a['Reason'].lower()
                kind=('profitLock' if 'проактивная фиксация' in reason else 'rescue' if 'проактивное сопровождение' in reason
                      else 'formula' if 'формул' in reason else 'stop' if 'панический стоп' in reason else 'other')
                if x['Stage']=='execution_candidates':
                    case['protectiveCandidates']+=int(kind in ('profitLock','rescue'))
                else:
                    case['attempts'].append(dict(at=t.isoformat(),kind=kind,stage=x['Outcome'],qty=a['Shares']))
    bars=json.loads((DATA/'minutes.json').read_bytes())
    for case,items in zip(counts,bars,strict=True):
        times=set(case.pop('times'))
        case['minutesWithDecision']=sum(at(x[0]) in times for x in items)
        case['withoutMatchingMinute']=[i for i,x in enumerate(items) if at(x[0]) not in times]
        case['attempts'].sort(key=lambda x:x['at'])
    return counts


if __name__=='__main__':
    rows=json.loads((DATA/'trades.json').read_bytes())['cases']
    result=review(rows)
    for r,c in zip(rows,result,strict=True):
        print(r['index'],c['decisions'],c['withQuote'],c['formulaExits'],c['protectiveCandidates'],
              c['configs'],Counter((a['kind'],a['stage']) for a in c['attempts']))
    write(Path(sys.argv[1]),result)
