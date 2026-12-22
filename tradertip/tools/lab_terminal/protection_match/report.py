"""Generate a self-contained view with only model positions and aggregates."""
from pathlib import Path
from datetime import datetime
import csv,gzip,json,sys

folder=Path(sys.argv[1])
base=Path(__file__).resolve().parents[3]/'docs/ui-audit/evidence'
def key(r):
    return '/'.join(str(r[k]) for k in ('mode','period','delay','cost'))
def stamp(s):
    return datetime.fromisoformat(s).strftime('%d.%m %H:%M')
def read(name):
    with (folder/name).open() as f:
        return list(csv.DictReader(f))
overlap=read('overlap.csv')
data={}
for r in read('effects.csv'):
    k=key(r)
    groups={x['group']:[int(x['positions']),int(x['losses']),float(x['net'])] for x in overlap if key(x)==k}
    old=base/('protection-weak-2026-12-20/results.json' if r['mode']=='weak' else 'proactive-week-2026-12-20/defense.json')
    prior,=[x for x in json.loads(old.read_bytes())['results'] if key(dict(x,mode=r['mode']))==k]
    data[k]=dict(base=float(prior['original']),variant=float(prior['defense']),
                 r={n:float(v) if n.endswith('Rub') else v for n,v in r.items()},
                 o=[groups[g] for g in ('samePair','sameTicker','otherTicker')],positions=[])
with gzip.open(folder/'positions.csv.gz','rt') as f:
    for p in csv.DictReader(f):
        if not (p['oldClosed'] and p['newClosed'] and p['newKind']==p['mode']+'_exit' and p['newClosed']<p['oldClosed']):
            continue
        n=int(p['matched'])
        before,after=[float(p[tag+'Net'])*n/int(p[tag+'Shares']) for tag in ('old','new')]
        assert abs(after-before-float(p['sale']))<1e-8 and n>0
        data[key(p)]['positions'].append([p['entered'],p['ticker']+' · '+p['number'],stamp(p['entered']),n,
             stamp(p['oldClosed']),before,after,float(p['sale']),stamp(p['newClosed'])])
assert __debug__ and len(data)==16 and all(len(x['positions'])==int(x['r']['earlier']) for x in data.values())
assert sum(x['r']['totalRub']<0 for x in data.values())==15
body=json.dumps(data,ensure_ascii=False,separators=(',',':'),allow_nan=False).replace('<',r'\u003c')
template=Path(__file__).with_name('template.html').read_text()
assert template.count('/*DATA*/')==1
doc=template.replace('/*DATA*/',body).encode()
if sys.argv[2:]==['--save']:
    with (folder/'index.html').open('xb') as f:
        f.write(doc)
else:
    assert not sys.argv[2:] and doc==(folder/'index.html').read_bytes()
print('Число строк ранних продаж в отчёте',sum(len(x['positions']) for x in data.values()))
