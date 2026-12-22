"""Extract only the phase timestamps for the already settled, audited positions."""
from pathlib import Path
import gzip,json,sys

HERE=Path(__file__).resolve().parent
sys.path.insert(0,str(HERE.parent/'protection_forward'))
import review as rv
from review import EV,DATA,START,CUT,at,ensure,observe,frames,RELEASE
DOC=EV/'protection-sessions-2026-12-21'
PRIOR=EV/'protection-forward-2026-12-21'


def book():
    trades=json.loads((DATA/'trades.json').read_bytes())['cases']
    result=[]
    for p in trades:
        result.append(dict(index=p['index'],ticker=p['ticker'],qty=p['qty'],begin=at(p['opened']),
                           end=at(p['closed']),closed=True,exact=True,exit=p['exit']))
    ensure(len(result)==20,'prior positions')
    return result


def collect():
    positions=book()
    observe(positions,frames(RELEASE,START,CUT))
    prior=json.loads((PRIOR/'week.json').read_bytes())['rows']
    report=[]
    for p,base in zip(positions,prior,strict=True):
        cycles=sorted(p['cycles'])
        ensure(not p['issues'] and len(cycles)==base['counts']['cycles'] and len(p['orders'])==1,'cycle count')
        first,last=p['orders'][0]['steps']
        ensure(first[1]=='placement_attempt' and last[1]=='placement_returned_success'
               and first[0]<=p['end']<=last[0],'submission')
        report.append(dict(index=p['index'],intervals=[[s.isoformat(),a.isoformat(),b.isoformat()] for s,a,b,e in cycles],
                           sending=[first[0].isoformat(),last[0].isoformat()]))
    ensure(sum(len(p['intervals']) for p in report)==5434,'incomplete intervals')
    return gzip.compress(rv.serialize(report),mtime=0)


if __name__=='__main__':
    raw=collect()
    target=DOC/'cycles.json.gz'
    if sys.argv[1:]==['--save']:
        with target.open('xb') as f:
            f.write(raw)
    else:
        ensure(not sys.argv[1:] and raw==target.read_bytes(),'intervals changed')
    print('Сверены 5 434 цикла и 20 интервалов отправки.')
