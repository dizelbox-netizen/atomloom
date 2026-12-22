"""Extend the history available for the original choices only. Never change the decision timestamp."""
from collections import defaultdict
from datetime import datetime, timedelta
from decimal import Decimal as D
import csv
import gzip
from pathlib import Path
import runpy
import sys

sys.path.insert(0,str(Path(__file__).resolve().parent))
from review import ap, DOC, FIXED, ensure, output, study, trend

PROTOCOL = 'f3d36daeb9dd9a05e6c32d550130606bf341e1875489b78dbbbdc6fa869c00ad'
MIN = timedelta(minutes=1)


def extend(bars, at):
    ensure(at.utcoffset()==timedelta(hours=3) and at.second==at.microsecond==0,'unrecognized time')
    cutoff = at.replace(minute=at.minute//5*5)
    start = at.replace(hour=0,minute=0)
    # Work backwards, stopping on the last print of each completed M5.
    points = []
    end = cutoff
    while end>start and len(points)<20:
        for n in range(1,6):
            stamp = end-n*MIN
            row = bars.get(stamp.isoformat())
            if row and row[4]>0:
                ensure(row[3]>0,'price')
                points.append((stamp,row[3]))
                break
        end -= 5*MIN
    points.reverse()
    # Independent check: assign prints to buckets in chronological order.
    buckets = {}
    for raw,b in bars.items():
        if raw<start.isoformat() or raw>=cutoff.isoformat() or b[4]<=0:
            continue
        t = datetime.fromisoformat(raw)
        ensure(t.utcoffset()==at.utcoffset() and start<=t<cutoff and not t.second and not t.microsecond,'timestamp')
        bucket = t.replace(minute=t.minute//5*5)
        if bucket not in buckets or buckets[bucket][0] < t:
            buckets[bucket] = (t,b[3])
    ensure(points==[buckets[t] for t in sorted(buckets)[-20:]],'disagreement in aggregation')
    if len(points)<20:
        return 'insufficient',len(points),''
    total=0.
    for _,close in points:
        total+=close
    return ('above' if points[-1][1]>total/20 else 'not_above'),20,points[0][0].isoformat()


def run():
    ensure(study.file_digest(DOC/'MORNING.md')==PROTOCOL, 'protocol')
    fixed = runpy.run_path(str(Path(__file__).resolve().parent.parent/'protection_fixed/analyze.py'))
    pins = fixed['inputs'](FIXED/'observations.json.gz')[3]
    with gzip.open(DOC/'purchases.csv.gz','rt') as f:
        purchases = [r for r in csv.DictReader(f) if r['mode']=='baseline']
    ensure(len(purchases)==3216,'control')
    groups=defaultdict(list)
    raw=[]
    for x in purchases:
        when=datetime.fromisoformat(x['at'])
        day=str(when.date())
        p,s=x['period'],x['ticker']
        bars=ap.pl.tape(s,day,pins[p][day][s])
        old=x['state']
        ensure(old==trend(bars,when),'original state')
        if old=='insufficient':
            state,n,earliest=extend(bars,when)
            ensure(n<20 or datetime.fromisoformat(earliest).hour<10,'unexpected extra print')
            raw.append(dict(period=p,delay=x['delay'],cost=x['cost'],ticker=s,strategy=x['strategy'],
                            at=x['at'],bars=n,earliest=earliest,state=state,net=x['originalNet']))
        else:
            # By construction no earlier bucket can affect the last 20.
            state=old
        groups[p,x['delay'],x['cost']].append((old,state,D(x['originalNet'])))
    summary=[]
    for k,g in groups.items():
        initial=sum(v for _,_,v in g)
        for label in ('session','extended','extra'):
            data=[(a if label=='session' else b,v) for a,b,v in g if label!='extra' or a=='insufficient']
            avoided=-sum((min(v,0) for s,v in data if s=='not_above'),D(0))
            missed=sum((max(v,0) for s,v in data if s=='not_above'),D(0))
            def size(kind):
                return sum(s==kind for s,v in data)
            def net(kind):
                return sum((v for s,v in data if s==kind),D(0))
            ensure(net('not_above')==missed-avoided,'cash')
            summary.append(dict(period=k[0],delay=k[1],cost=k[2],window=label,entries=len(data),
                above=size('above'),aboveNet=net('above'),belowOrEqual=size('not_above'),belowOrEqualNet=net('not_above'),
                unknown=size('insufficient'),unknownNet=net('insufficient'),avoided=avoided,missed=missed,
                change=avoided-missed,remainingNet=initial+avoided-missed if label!='extra' else ''))
    ensure(len(summary)==24 and len(raw)==sum(x['unknown'] for x in summary if x['window']=='session'),'totals')
    return {'morning.csv':output(summary),'morning-entries.csv.gz':gzip.compress(output(raw),mtime=0)}


if __name__=='__main__':
    ensure(sys.argv[1:] in ([],['--save']),'usage')
    for name,content in run().items():
        if sys.argv[1:]:
            with (DOC/name).open('xb') as f:
                f.write(content)
        else:
            ensure(content==(DOC/name).read_bytes(),'different classification')
    print('Сверены утренние наблюдения всех восьми контрольных прогонов.')
