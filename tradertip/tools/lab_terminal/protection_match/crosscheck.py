"""Recheck the published allocation using independent arithmetic on the closed rows."""
from pathlib import Path
from decimal import Decimal as D
from collections import defaultdict
import csv,gzip,sys


def validate(folder):
    with (folder/'effects.csv').open() as f:
        summaries=list(csv.DictReader(f))
    def key(r):
        return tuple(r[k] for k in ('mode','period','delay','cost'))
    groups=defaultdict(list)
    with gzip.open(folder/'positions.csv.gz','rt') as f:
        for row in csv.DictReader(f):
            groups[key(row)].append(row)
    assert len(groups)==len(summaries)==16 and set(groups)==set(map(key,summaries))
    for line in summaries:
        rows=groups[key(line)]
        idx={(p['number'],p['ticker'],p['entered'],p['price']) for p in rows}
        assert len(rows)==len(idx)
        totals=defaultdict(int)
        for p in rows:
            a,b=p['oldClosed'],p['newClosed']
            x,y=D(p['oldNet'] or '0'),D(p['newNet'] or '0')
            q,r=int(p['oldShares'] or '0'),int(p['newShares'] or '0')
            n=int(p['matched'])
            assert bool(a)==bool(p['oldNet']) and bool(b)==bool(p['newNet'])
            totals['old']+=bool(a)
            totals['new']+=bool(b)
            totals['closedRub']+=y-x
            if a and b:
                totals['paired']+=1
                assert n>0 and n==min(q,r)
                # Remove the excess shares on one side, then compare proceeds.
                size=y*(r-q)/r if r>q else x*(r-q)/q
                change=y-x-size
                totals['saleRub']+=change
                totals['sizeRub']+=size
                assert abs(change-D(p['sale']))<D('1e-11') and abs(size-D(p['size']))<D('1e-11')
                if p['newKind']==line['mode']+'_exit' and b<a:
                    totals['earlier']+=1
                    totals['earlierRub']+=change
                    totals['better']+=change>0
                    totals['worse']+=change<0
                    totals['lost']+=x>0>y
                    totals['saved']+=x<0<y
            else:
                assert not n and not D(p['sale']) and not D(p['size'])
                totals['mixRub']+=y-x
                totals['added']+=bool(b)
                totals['removed']+=bool(a)
        for field,value in totals.items():
            assert abs(value-D(line[field]))<D('1e-9'),(key(line),field)
        assert totals['closedRub']+D(line['unclosedRub'])==D(line['totalRub'])
    print('Проверено строк сопоставления',sum(map(len,groups.values())))


if __name__=='__main__':
    if not __debug__:
        raise ValueError('checks disabled')
    validate(Path(sys.argv[1]))
