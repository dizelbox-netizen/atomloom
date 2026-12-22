"""Standalone, read-only evidence viewer. No account paths or network services."""
from collections import defaultdict
from pathlib import Path
import json
import sys

sys.path.insert(0,str(Path(__file__).resolve().parent))
from effects import read,key,header,write,check


def clock(value):
    return value[5:16].replace('T',' ') if value else ''


def build():
    attempts=defaultdict(list)
    for r in read('attempts.csv.gz'):
        attempts[key(r),r['opened']].append([clock(r['signal']),clock(r['resolved']),r['reason'],r['limit'],r['price'],r['offered']])
    entries=defaultdict(list)
    for r in read('paired.csv.gz'):
        k=key(r)
        orders=attempts.pop((k,r['opened']),[])
        entries[k].append([r['ticker'],r['strategy'],clock(r['opened']),r['shares'],r['kind'] or r['state'],
                           float(r['total']),float(r['formulaTotal']),float(r['benefit']),
                           clock(r['closed']),clock(r['formulaClosed']),clock(r['formulaAt']),orders])
    check(not attempts,'order')
    data=[]
    for r in read('comparison.csv'):
        k=key(r)
        accounts=[]
        for mode in ('paired','formula','pause'):
            a,=[x for x in read(mode+'-accounts.csv') if key(x)==k]
            accounts.append({field:float(a[field]) for field in ('entries','gross','executionCosts','net','drawdownPct')})
        data.append(dict(**header(k),accounts=accounts,items=entries[k]))
    source=Path(__file__).with_name('viewer.html.in').read_text()
    check(source.count('REPLAY_DATA')==1,'template')
    payload=json.dumps(data,separators=(',',':')).replace('<',r'\u003c')
    return source.replace('REPLAY_DATA',payload).encode()


if __name__=='__main__':
    check(sys.argv[1:] in ([],['--save']),'arguments')
    write({'index.html':build()},len(sys.argv)>1)
