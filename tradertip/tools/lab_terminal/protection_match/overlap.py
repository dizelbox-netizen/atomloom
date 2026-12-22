"""Descriptive breakdown. A time overlap does not imply an avoidable loss."""
from pathlib import Path
from datetime import datetime as DT
from decimal import Decimal as D
from bisect import bisect_right
from collections import defaultdict
import csv,gzip,sys,io

TAGS=('samePair','sameTicker','otherTicker','outside','oldUnclosed')


def compare(folder):
    groups=defaultdict(list)
    def key(x):
        return tuple(x[k] for k in ('mode','period','delay','cost'))
    with gzip.open(folder/'positions.csv.gz','rt') as f:
        for row in csv.DictReader(f):
            groups[key(row)].append(row)
    with (folder/'effects.csv').open() as f:
        totals={key(row):row for row in csv.DictReader(f)}
    assert groups.keys()==totals.keys() and len(groups)==16
    result=[]
    for k,rows in groups.items():
        windows=sorted([(DT.fromisoformat(t['newClosed']),DT.fromisoformat(t['oldClosed']),t['number'],t['ticker'])
                 for t in rows if t['oldClosed'] and t['newClosed'] and t['newKind']==k[0]+'_exit' and t['newClosed']<t['oldClosed']])
        assert all(a[1]<=b[0] for a,b in zip(windows,windows[1:])) and len(windows)==int(totals[k]['earlier'])
        starts=[w[0] for w in windows]
        values={tag:[] for tag in TAGS}
        for trade in rows:
            if trade['oldClosed'] or not trade['newClosed']:
                continue
            at=DT.fromisoformat(trade['entered'])
            i=bisect_right(starts,at)-1
            if trade['oldShares']:
                tag='oldUnclosed'
            elif i<0 or windows[i][1]<=at:
                tag='outside'
            else:
                start,finish,n,t=windows[i]
                assert start<=at<finish
                tag='otherTicker' if trade['ticker']!=t else 'samePair' if trade['number']==n else 'sameTicker'
            values[tag].append(D(trade['newNet']))
        assert sum(map(len,values.values()))==int(totals[k]['added'])
        assert sum(sum(x) for x in values.values())==D(totals[k]['addedRub'])
        for tag in TAGS:
            xs=values[tag]
            result.append(dict(mode=k[0],period=k[1],delay=k[2],cost=k[3],group=tag,positions=len(xs),
                wins=sum(x>0 for x in xs),losses=sum(x<0 for x in xs),net=sum(xs,D(0))))
    target=io.StringIO()
    writer=csv.DictWriter(target,fieldnames=list(result[0]),lineterminator='\n')
    writer.writeheader()
    writer.writerows(result)
    return target.getvalue().encode()


if __name__=='__main__':
    if not __debug__:
        raise ValueError('checks disabled')
    dest=Path(sys.argv[1])
    raw=compare(dest)
    if sys.argv[2:]==['--save']:
        with (dest/'overlap.csv').open('xb') as stream:
            stream.write(raw)
    else:
        assert not sys.argv[2:] and (dest/'overlap.csv').read_bytes()==raw
    print('Сверены все новые закрытые позиции и интервалы ранних продаж.')
