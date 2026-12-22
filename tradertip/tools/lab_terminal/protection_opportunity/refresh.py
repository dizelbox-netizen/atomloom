"""Re-read the final closed trade with later available candles. Preserve the earlier snapshot."""
import json
import os
import sys
import tempfile
from pathlib import Path
from unittest.mock import patch
from hashlib import sha256

HERE=Path(__file__).resolve().parent
sys.path.insert(0,str(HERE.parent/'protection_quotes'))
import proof
check=proof.check
sys.path.insert(0,str(proof.COVER))
import intervals
import decisions
from weekly_capture import DATA, ensure, write, at, minutes

def update(dest):
    t=check.audit.read('trades.json')['cases'][-1]
    ensure(t['ticker']=='MAGN' and t['index']==20 and at(t['opened']).date()==at(t['closed']).date() and
           at(t['opened']).date().isoformat()=='2026-12-20','unexpected trade')
    original=check.audit.read('minutes.json')[-1]
    bars=minutes(t['ticker'],at(t['opened']),at(t['closed']))
    ensure(len(bars)==226 and len(original)==215 and bars[:215]==original,'unexpected change')
    with tempfile.TemporaryDirectory(dir='/private/tmp',prefix='tt-coverage.') as tmp:
        d=Path(tmp)
        write(d/'trades.json',dict(cases=[t]))
        write(d/'minutes.json',[bars])
        with patch.object(decisions,'DATA',d), patch.object(intervals,'DATA',d), patch.object(decisions,'START',at(t['opened'])):
            events=decisions.review([t])
            write(d/'decisions.json',events)
            [clock]=intervals.measure()['rows']
        prev=check.audit.read('decisions.json')[-1]
        for k,v in prev.items():
            if k not in ('minutesWithDecision','withoutMatchingMinute'):
                ensure(events[0][k]==v,'changed decisions '+k)
    previous=json.loads((check.TIME/'intervals.json').read_bytes())['rows'][-1]
    for k in ['within','overlap']:
        ensure([i for i in clock[k] if i<215]==previous[k],'changed previous intervals')
    write(dest/'addition.json',dict(index=20,extra=bars[215:],clock=clock))
    print('MAGN',clock['minutes'],clock['decision'],clock['candidateWithin'],clock['candidateOverlap'],flush=True)


def series(folder):
    addition=json.loads((folder/'addition.json').read_bytes())
    cases=check.audit.read('minutes.json')
    cases[-1].extend(addition['extra'])
    clocks=json.loads((check.TIME/'intervals.json').read_bytes())['rows']
    clocks[-1]=addition['clock']
    ensure(len(addition['extra'])==11 and len(cases[-1])==clocks[-1]['minutes']==226,'missing minutes')
    return cases,clocks


def rerun(folder,dest):
    cases,clocks=series(folder)
    groups={'full':cases}
    for mode in ('decision','within','overlap'):
        def keep(r):
            return sorted(set(range(r['minutes']))-{v['index'] for v in r['unmatched']}) if mode=='decision' else r[mode]
        groups[mode]=[[seq[i] for i in keep(c)] for seq,c in zip(cases,clocks,strict=True)]
    data=dict(minutes={k:sum(map(len,bars)) for k,bars in groups.items()},comparison={},executionAuthorized=False,validatedOOS=False)
    trades=check.audit.read('trades.json')['cases']
    with tempfile.TemporaryDirectory(dir='/private/tmp',prefix='tt-updated.') as temp:
        root=Path(temp)
        proof.build(root)
        for label in ('last','bid'):
            reference=json.loads((check.DOC/('trace.json' if label=='last' else 'bid.json')).read_bytes())
            previous=list(map(check.signal,reference))
            data['comparison'][label]={}
            for group,bars in groups.items():
                a,b=[check.run(root/k,trades,bars,label=='bid') for k in ('original','patched')]
                ensure(a==b and list(map(check.signal,a))==previous,'changed signals')
                if group=='full':
                    ensure(a[:-1]==reference[:-1] and a[-1]['Minutes']==226,'unexpected trace')
                data['comparison'][label][group]=dict(signals=sum(bool(s) for s in previous),last=a[-1],
                    digest=sha256(json.dumps(a,sort_keys=True).encode()).hexdigest())
    write(dest/'rerun.json',data)
    print(data['minutes'],flush=True)


if __name__=='__main__':
    os.umask(0o077)
    if sys.argv[1]=='capture':
        update(Path(sys.argv[2]))
    elif sys.argv[1]=='rerun':
        rerun(Path(sys.argv[2]),Path(sys.argv[3]))
    else:
        raise ValueError('mode')
