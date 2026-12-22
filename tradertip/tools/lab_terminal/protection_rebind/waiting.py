"""Bounds for the 46 competing signals conditional on unchanged purchases and sizes."""
from collections import defaultdict
from datetime import datetime, timedelta
from decimal import Decimal as D
from pathlib import Path
from runpy import run_path
import csv
import gzip
import io
import sys

HERE=Path(__file__).resolve().parent
DOC=run_path(str(HERE/'bench.py'))['DOC']
PAIR=DOC.parent/'protection-pair-2026-12-21'
KEY=['period','delay','cost']


def require(value,why):
    if not value:
        raise ValueError(why)


def load(name):
    f=PAIR/name
    with (gzip.open(f,'rt') if f.suffix=='.gz' else f.open()) as src:
        return list(csv.DictReader(src))


def ident(r):
    return tuple(r[k] for k in KEY)


def buy(r):
    return ident(r)+(r['ticker'],r['strategy'],r['opened'])


def at(s):
    t=datetime.fromisoformat(s)
    require(t.utcoffset()==timedelta(hours=3),'clock')
    return t


def csv_data(rows):
    s=io.StringIO()
    writer=csv.DictWriter(s,fieldnames=list(rows[0]),lineterminator='\n')
    writer.writeheader()
    writer.writerows(rows)
    return s.getvalue().encode()


def calculate(purchases,attempts,waiting,summary):
    require(tuple(map(len,(purchases,attempts,waiting,summary)))==(3216,3302,46,8),'counts')
    orders={buy(x):x for x in purchases}
    signals={buy(x):x for x in waiting}
    require(len(orders)==3216 and len(signals)==46 and len({ident(r) for r in summary})==8,'duplicate key')
    blocked={}
    attempts_by_buy=defaultdict(int)
    for a in attempts:
        k=buy(a)
        p=orders[k]
        attempts_by_buy[k]+=1
        require(a['shares']==p['shares'] and int(a['attempt'])==attempts_by_buy[k],'attempt')
        if not p['formulaAt'] or not at(a['signal'])<at(p['formulaAt'])<at(a['resolved']):
            continue
        require(k in signals and k not in blocked,'unknown overlap')
        w=signals[k]
        require(all(v==(a if f in ('signal','attempt','reason','resolved') else p)[f] for f,v in w.items()),'different window')
        require(at(p['opened'])<at(a['signal']) and int(p['formulaLeft'])==0 and
                at(p['formulaAt'])<at(p['formulaClosed']) and at(a['resolved'])<=at(p['closed']),'bad closing time')
        require(at(p['closed']).date()==at(p['formulaClosed']).date() and not D(p['formulaMark']) and not D(p['mark']),'cross-day')
        blocked[k]=a
    require(blocked.keys()==signals.keys(),'missing overlap')
    totals=[]
    rows=[]
    for h in summary:
        k=ident(h)
        seq=sorted((x for x in purchases if ident(x)==k),key=lambda r:at(r['opened']))
        require(len(seq)>0 and not seq[-1]['closed'],'residual')
        require(all(at(x['closed'])<=at(y['decision'])<at(y['opened']) for x,y in zip(seq,seq[1:])),'overlap')
        original=all_formula=best=worst=D(0)
        diffs=[]
        for index,x in enumerate(seq):
            require(int(x['attempts'])==attempts_by_buy[buy(x)],'missing attempt')
            current=D(x['total'])
            require(current==D(x['net'])+D(x['mark']),'cash')
            original+=current
            alternative=current
            if buy(x) in blocked:
                a=blocked[buy(x)]
                alternative=D(x['formulaTotal'])
                require(current-alternative==D(x['benefit']),'delta')
                next_decision=seq[index+1]['decision'] if index+1<len(seq) else ''
                require(next_decision and at(x['formulaClosed'])<=at(next_decision),'incompatible with next entry')
                change=alternative-current
                diffs.append(change)
                rows.append(dict(**signals[buy(x)],shares=x['shares'],limit=a['limit'],parts=x['parts'],
                                 formulaParts=x['formulaParts'],nextDecision=next_decision,formulaDelta=change))
            all_formula+=alternative
            best+=max(current,alternative)
            worst+=min(current,alternative)
        formula=D(h['formula'])
        require(original==D(h['protected']) and original-formula==D(h['portfolioBenefit']),'reference')
        require(best>=original>=worst and worst<=all_formula<=best and all_formula-original==sum(diffs),'bounds')
        totals.append(dict(**{f:h[f] for f in KEY},entries=len(seq),windows=len(diffs),better=sum(d>0 for d in diffs),
                           worse=sum(d<0 for d in diffs),equal=diffs.count(0),original=original,onlyOverlapsChanged=all_formula,
                           delta=all_formula-original,bestOfTwo=best,worstOfTwo=worst,maxGain=best-original,
                           fullFormulaAccount=formula,remainingGap=formula-best))
    require(len(rows)==46 and sum(r['entries'] for r in totals)==3216,'coverage')
    return rows,totals


def inputs():
    return [load(n) for n in ('paired.csv.gz','attempts.csv.gz','waiting.csv','comparison.csv')]


if __name__=='__main__':
    rows,totals=calculate(*inputs())
    for name,data in [('overlaps.csv',rows),('bounds.csv',totals)]:
        f=DOC/name
        raw=csv_data(data)
        if sys.argv[1:]==['publish'] and not f.exists():
            f.write_bytes(raw)
        require(raw==f.read_bytes(),name)
    print('По 46 совпадениям',*(sum(t[k] for t in totals) for k in ('better','worse','equal')),
          'Осталось отставание',sum(t['remainingGap']>0 for t in totals),'из',len(totals))
