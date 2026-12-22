"""Recheck both additional candidate windows together against the original price rules."""
from hashlib import sha256
from decimal import Decimal as D
import json
from pathlib import Path
import shutil
import signal
import sys
import tempfile

HERE=Path(__file__).resolve().parent
sys.path.insert(0,str(HERE.parent/'protection_controls'))
import impact
from impact import check,ensure,refresh,build


def run(root,study):
    bars,clocks=refresh.series(impact.DOC)
    trades=check.audit.read('trades.json')['cases']
    before=json.loads((refresh.DATA.parent/'protection-controls-2026-12-20/impact.json').read_bytes())
    extra=[r for r in study['extra'] if r['stage']=='capture_error']
    ensure([(r['index'],r['bar'],r['actions']) for r in extra]==[(2,30,0),(19,120,0)],'unexpected gaps')
    keep=[set(c['overlap']) for c in clocks]
    original=[sorted(s) for s in keep]
    for record in extra:
        i,j=record['index']-1,record['bar']
        ensure(bars[i][j][0]==record['minute'] and j not in keep[i],'overlap')
        keep[i].add(j)
    groups=dict(original=original,extended=[sorted(s) for s in keep],full=[list(range(len(b))) for b in bars])
    result=dict(minutes={k:sum(map(len,g)) for k,g in groups.items()},models={},bookCoverage=None,
                executionAuthorized=False,validatedOOS=False)
    for label in ('last','bid'):
        result['models'][label]={}
        for name,g in groups.items():
            seq=[[b[j] for j in indexes] for b,indexes in zip(bars,g,strict=True)]
            rows=check.run(root,trades,seq,label=='bid')
            notes=[r.pop('Observations') for r in rows]
            digest=sha256(json.dumps(rows,sort_keys=True).encode()).hexdigest()
            if name!='extended':
                ensure(digest==before['models'][label]['full' if name=='full' else 'overlap']['digest'],'reference changed')
            signals=[check.signal(r) for r in rows]
            ensure(signals==before['models'][label]['full']['signals'],'changed first signals')
            gaps=[]
            for record in extra:
                i,j=record['index']-1,record['bar']
                ensure(not signals[i],'unexpected signal')
                if j not in g[i]:continue
                trade=trades[i]
                o=notes[i][g[i].index(j)]
                bid,limit=check.prices(D(bars[i][j][2]),D(trade['tick']),label=='bid')
                ensure(refresh.at(o['At'])==refresh.at(record['minute']) and not o['Signal'] and
                       bid==D(str(o['Bid'])) and limit==D(str(o['Limit'])) and
                       abs(D(str(o['Net']))-check.net(trade,limit))<D('1e-7'),'observation mismatch')
                gaps.append(dict(index=i+1,at=o['At'],signal=o['Signal'],lock=o['Lock'],rescue=o['Rescue'],
                                 bid=bid,limit=limit,netRub=check.net(trade,limit)))
            result['models'][label][name]=dict(digest=digest,signals=signals,gaps=gaps)
    return result


if __name__=='__main__':
    for sig in (signal.SIGHUP,signal.SIGTERM): signal.signal(sig,impact.interrupt)
    data=json.loads(Path(sys.argv[1]).read_bytes())
    with tempfile.TemporaryDirectory(dir='/private/tmp',prefix='tt-missing.') as d:
        root=Path(d)
        ensure(shutil.disk_usage(root).free>6*2**30,'space')
        build(root)
        result=run(root,data)
    ensure(not root.exists(),'temporary directory remains')
    refresh.write(Path(sys.argv[2]),result)
    print(result['minutes'],result['models']['last']['extended']['gaps'])
