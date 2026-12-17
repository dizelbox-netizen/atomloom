"""Weekly cross-sectional return study. No broker API. Signal construction is prefix-only."""
import argparse
from collections import defaultdict
from datetime import date, timedelta
from pathlib import Path
import numpy as np
from daily_shock import ROOT, TERMS, SYMBOLS, SAFE, checked, file_digest, read, save, require, sha, pack

HISTORY = ROOT/'data/quant/history'
PANELS = ['1e083d3b311696ba0ea657fe3d11a9a632e011fc6c7c3d4892f6516b210fc7c6',
          '244fa57685a2d981050210008a4be7c84718918af04f2c0fcf4ec6811e638e13']
WINDOWS = [('2020-01-01','2021-12-31'), ('2022-01-01','2023-12-31'),
           ('2024-01-01','2025-12-31'), ('2026-01-01','2026-11-30')]
RULES = ('model','margin','breadth','momentum','liquid','marginControl','breadthControl')
FIELDS = ('day','week','month','quarter','volatility','volume','location','high','gap')
THRESHOLD = (1+.0024)/(1-.0024)-1+.002


def offset(d,n):
    return (date.fromisoformat(d)+timedelta(days=n)).isoformat()


def register(dest):
    inputs={p.stem:file_digest(p) for p in sorted(HISTORY.glob('[A-Z]*.json')) if not p.is_symlink()}
    require(len(inputs)==112 and set(SYMBOLS)<=inputs.keys())
    plan=dict(design=file_digest(dest/'PROTOCOL.md'), module=file_digest(Path(__file__)), inputs=inputs,
              panels=PANELS, symbols=SYMBOLS, windows=WINDOWS, rules=RULES, threshold=THRESHOLD,
              dataKind='PREVIOUSLY_VIEWED_HISTORY', **SAFE)
    f=dest/'plan.json'
    if f.exists():
        require(file_digest(f)==sha(pack(plan)))
    else:
        save(f,plan)
    return plan


def load(plan):
    panels=[checked(TERMS/'daily'/(d+'.json'),d) for d in plan['panels']]
    require(set(panels[1]['candles'])==set(plan['inputs']))
    data={}
    audit={}
    for t,pin in plan['inputs'].items():
        p=next(panel for panel in panels if t in panel['candles'])
        start=min(p['coveredDays'])
        by={}
        conflicts=set()
        history=checked(HISTORY/(t+'.json'),pin)
        seen={}
        for r in history:
            d=r['d']
            if d in seen and seen[d]!=r:
                conflicts.add(d)
            seen[d]=r
            if '2016-10-10'<=d<start:
                by[d]=r
        require(not conflicts.intersection(by))
        old=max(by) if by else None
        first=None
        for r in p['candles'][t]:
            d=r['Begin'][:10]
            if d>'2026-11-30':
                continue
            require(d>=start and d not in by)
            by[d]=dict(d=d,o=r['Open'],h=r['High'],l=r['Low'],c=r['Close'],v=r['Volume'])
            first=min(first or d,d)
        if old and first:
            require(abs(by[first]['o']/by[old]['c']-1)<.20)
        for d,b in by.items():
            require(b['v']>=0 and 0<b['l']<=min(b['c'],b['o'])<=max(b['c'],b['o'])<=b['h'])
        data[t]={d:by[d] for d in sorted(by) if date.fromisoformat(d).weekday()<5}
        audit[t]=dict(earliest=min(data[t]),last=max(data[t]),join=first,observations=len(data[t]),
                      conflictsReplaced=len(conflicts),removed=len(conflicts-set(by)))
    return data,audit


def observation(window):
    """Return unscaled features at the close. No reads beyond the supplied trailing window."""
    if len(window)!=61 or date.fromisoformat(window[-1]['d']).weekday()!=1:
        raise ValueError('expected 61 observations ending on Tuesday')
    if any(not a['d']<b['d'] or (date.fromisoformat(b['d'])-date.fromisoformat(a['d'])).days>10
           for a,b in zip(window,window[1:])):
        return None
    close=[r['c'] for r in window]
    price=close[-1]
    last=window[-1]
    vol=[r['v'] for r in window[-20:]]
    if sum(vol)<=0 or last['v']<=0:
        return None
    liquidity=float(np.median([r['c']*r['v'] for r in window[-20:]]))
    moves=[price/close[-1-k]-1 for k in (1,5,20,60)]
    spread=last['h']-last['l']
    moves.extend([float(np.std(np.diff(np.log(close[-21:])))),4*sum(vol[-5:])/sum(vol),
                  (price-last['l'])/spread if spread else .5,
                  price/max(r['h'] for r in window[-20:])-1,
                  last['o']/close[-2]-1])
    return dict(raw=moves,up=price>sum(close[-20:])/20,liquidity=liquidity)


def ranks(a):
    """Centered percentile with average rank for ties."""
    if len(a)<2 or not np.isfinite(a).all():
        raise ValueError('invalid peer sample')
    return ((a[:,None,:]>a[None,:,:]).sum(axis=1)-(a[:,None,:]<a[None,:,:]).sum(axis=1))/(len(a)-1)


def features(data):
    dates=defaultdict(dict)
    for t,by in data.items():
        rs=list(by.values())
        for i in range(60,len(rs)):
            day=rs[i]['d']
            if date.fromisoformat(day).weekday()!=1:
                continue
            row=observation(rs[i-60:i+1])
            if row is not None:
                dates[day][t]=row
    result={}
    for d,group in sorted(dates.items()):
        if len(group)<20:
            continue
        names=sorted(group)
        raw=np.array([group[t]['raw'] for t in names])
        rel=ranks(raw)
        breadth=sum(group[t]['up'] for t in names)/len(names)
        pulse=2*breadth-1
        median=float(np.median(raw[:,1]))
        x=np.column_stack([np.ones(len(names)),rel,np.full(len(names),pulse),
                           np.full(len(names),median),rel*pulse])
        result[d]={t:dict(x=x[i],liquidity=group[t]['liquidity'],breadth=breadth,
                          momentum=group[t]['raw'][2]) for i,t in enumerate(names)
                   if group[t]['liquidity']>=50e6}
    return result


def fit(year,observations,data):
    """One unit of training weight per signal week, using only known outcomes."""
    cutoff=f'{year}-01-01'
    dim=3+2*len(FIELDS)
    penalty=np.eye(dim)
    penalty[0,0]=0
    xtx=np.zeros((dim,dim))
    xty=np.zeros(dim)
    n=weeks=0
    last=None
    for d,items in sorted(observations.items()):
        entry,exit_day=offset(d,1),offset(d,7)
        if d<'2017-01-01' or exit_day>=cutoff:
            continue
        xy=[]
        for t,info in items.items():
            bars=data[t]
            if entry in bars and exit_day in bars:
                xy.append((info['x'],bars[exit_day]['o']/bars[entry]['o']-1))
        if not xy:
            continue
        x=np.array([r[0] for r in xy])
        y=np.clip([r[1] for r in xy],-.15,.15)
        xtx+=np.einsum("ki,kj->ij",x,x,optimize=False)/len(x)
        xty+=np.einsum("ki,k->i",x,y,optimize=False)/len(x)
        weeks+=1
        n+=len(x)
        last=exit_day
    if weeks<50 or last>=cutoff:
        raise ValueError('incomplete training horizon')
    coef=np.linalg.solve(xtx+penalty,xty)
    if not np.isfinite(coef).all():
        raise ValueError('invalid coefficients')
    return dict(year=year,lastOutcome=last,weeks=weeks,n=n,coefficients=coef.tolist())


def decisions(year,observations,model,allowed,omit=''):
    if model['year']!=year or model['lastOutcome']>=f'{year}-01-01':
        raise ValueError('future training label')
    result={}
    for d,rows in sorted(observations.items()):
        if not d.startswith(str(year)):
            continue
        choices={t:v for t,v in rows.items() if t in allowed and t!=omit}
        if not choices:
            continue
        scores={t:float(np.einsum('i,i',r['x'],model['coefficients'],optimize=False)) for t,r in choices.items()}
        top=min(scores,key=lambda t:(-scores[t],t))
        active=scores[top]>THRESHOLD
        breadth=choices[top]['breadth']
        both=active and breadth>=.5
        liquid=min(choices,key=lambda t:(-choices[t]['liquidity'],t))
        result[d]=dict(model=top,margin=top if active else None,breadth=top if both else None,
                       momentum=min(choices,key=lambda t:(-choices[t]['momentum'],t)),
                       liquid=liquid,marginControl=liquid if active else None,
                       breadthControl=liquid if both else None,forecast=scores[top],market=breadth,
                       available=len(choices), ranked=sorted(scores,key=lambda t:(-scores[t],t)))
    return result


def train(dest):
    plan=register(dest)
    data,stats=load(plan)
    x=features(data)
    models={}
    choices={'all':{},'core':{}}
    for year in range(2020,2027):
        model=fit(year,x,data)
        models[str(year)]=model
        for k,allowed in [('all',set(data)),('core',set(SYMBOLS))]:
            choices[k].update(decisions(year,x,model,allowed))
        print(year,model['weeks'],model['n'],model['lastOutcome'],flush=True)
    save(dest/'signals.json',dict(plan=sha(pack(plan)),coverage=stats,training=models,choices=choices,**SAFE))


if __name__=='__main__':
    cli=argparse.ArgumentParser()
    cli.add_argument('dest',type=Path)
    train(cli.parse_args().dest)
