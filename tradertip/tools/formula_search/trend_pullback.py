"""Offline D1 trend experiment with independent signals and a leave-one-stock-out replay."""
import argparse
from collections import defaultdict
from decimal import Decimal as D
import json
from pathlib import Path

from daily_shock import (COSTS, EVIDENCE, SAFE, SYMBOLS, WINDOWS, checked, file_digest,
                         formula as daily_template, offline, pack, protocol, read, replay_cases,
                         require, save, settings, sha)
from daily_shock_history import evaluate, load, prepare
from daily_shock_verify import compare, inspect_runs

KINDS=('trend','dip','quiet','turn','breakout')
ORDERS=('alphabetical','reverse')
PARENT=EVIDENCE/'session-shock-2026-12-16'
HARD='double-cost-delay'


def formula(kind,tickers):
    rules=daily_template('fixed',tickers)
    conditions=['bars.close > lag(bars.close, 20)', 'bars.close > lag(sma(bars.close, 20), 1)']
    if kind not in KINDS:
        raise ValueError('unknown entry')
    if kind in ('dip','quiet','turn'):
        conditions.append('lag(bars.close, 1) < lag(bars.close, 2)')
    if kind in ('dip','quiet'):
        conditions.append('bars.close < lag(bars.close, 1)')
    if kind=='quiet':
        conditions.append('bars.volume < lag(sma(bars.volume, 20), 1)')
    if kind=='turn':
        conditions.append('bars.close > lag(bars.high, 1)')
    if kind=='breakout':
        conditions.append('bars.close > lag(high(bars.high, 20), 1)')
    return dict(rules,entryFormula='signal(when('+' and '.join(conditions)+', 1, 0))')


def signal(kind,bars,i):
    if kind not in KINDS or i<20 or i>=len(bars):
        raise ValueError('invalid trend history or kind')
    past=bars[i-20:i]
    now=bars[i]
    price=now['c']
    # Use the same oldest-to-newest addition order on Python versions with
    # compensated sum. Inputs are binary64 in the Go decision engine.
    def mean(key):
        s=0.
        for b in past:
            s+=float(b[key])
        return s/20
    if price<=past[0]['c'] or price<=mean('c'):
        return False
    if kind=='trend':
        return True
    if kind=='breakout':
        return price>max(b['h'] for b in past)
    if past[-1]['c']>=past[-2]['c']:
        return False
    if kind=='turn':
        return price>past[-1]['h']
    return price<past[-1]['c'] and (kind=='dip' or now['v']<mean('v'))


def events(data,kind):
    by=defaultdict(set)
    for t,rs in data.items():
        for i in range(20,len(rs)):
            if signal(kind,rs,i):
                by[rs[i]['d']].add(t)
    return by


def leader(trades):
    if not trades:
        raise ValueError('no historical leader')
    money=defaultdict(D)
    lo,hi=WINDOWS['first']
    for t in trades:
        require(lo<=t['signal']<t['entered']<t['exited']<=hi and t['ticker'] in SYMBOLS)
        money[t['ticker']]+=D(t['net'])
    winner=min(money,key=lambda x:(-money[x],x))
    return dict(ticker=winner,closedNet=str(money[winner]),digest=sha(pack(trades)))


def bind(dest,build):
    baseline=protocol(PARENT,build)
    require(sha(pack(baseline))==file_digest(PARENT/'plan.json'))
    exe=settings(baseline['config']['config'])[0]/'requirements'
    selections={}
    for order in ORDERS:
        template=baseline['selections']['fixed-'+order]
        for i,kind in enumerate(KINDS):
            rules=formula(kind,template['tickers'])
            info=json.loads(offline(str(exe),stdin=pack(rules)))
            require(info['history']<=30 and len(info['version'])==64)
            rule=dict(template['strategies'][0],number=991620000+i,version=info['version'],rules=rules)
            selections[kind+'-'+order]=dict(template,strategies=[rule])
    return dict(baseline,parent=sha(pack(baseline)),selections=selections,design=file_digest(dest/'PROTOCOL.md'))


def lock(path,doc):
    pin=sha(pack(doc))
    if not path.exists():
        save(path,doc)
    require(file_digest(path)==pin)
    return pin


def register(dest,build):
    original=bind(dest,build)
    pin=lock(dest/'initial.json',original)
    print('design locked',pin,flush=True)
    history=load(original,'2025-12-31')
    first={t:[b for b in rows if b['d']<=WINDOWS['first'][1]] for t,rows in history.items()}
    calendar,gaps=prepare(first)
    labels={k:events(first,k) for k in KINDS}
    leaders={}
    modes=dict(original['selections'])
    for name,sel in original['selections'].items():
        kind=name.split('-')[0]
        train=evaluate(calendar,gaps,labels[kind],sel['tickers'],WINDOWS['first'],HARD)
        top=leader(train['trades'])
        leaders[name]=top
        stock=top['ticker']
        rule=sel['strategies'][0]
        keep={t:v for t,v in rule['modes'].items() if t!=stock}
        require(len(keep)==len(SYMBOLS)-1)
        modes[name+'-omit']=dict(sel,strategies=[dict(rule,modes=keep)])
    spec=dict(original,initial=pin,leaders=leaders,selections=modes)
    runpin=lock(dest/'plan.json',spec)
    print('selections locked',runpin,len(modes),flush=True)
    calendar,gaps=prepare(history)
    signals={k:events(history,k) for k in KINDS}
    results={}
    for name,sel in modes.items():
        kind=name.split('-')[0]
        allowed=[t for t in sel['tickers'] if t in sel['strategies'][0]['modes']]
        for label,bounds in WINDOWS.items():
            for cost in COSTS:
                result=evaluate(calendar,gaps,signals[kind],allowed,bounds,cost)
                if label=='first' and cost==HARD and name in leaders:
                    require(leader(result['trades'])==leaders[name])
                results['/'.join([name,label,cost])]=result
    require(len(results)==80)
    lock(dest/'daily.json',dict(plan=runpin,results=results,**SAFE))
    print('daily',len(results),'profitable',sum(x['net']>0 for x in results.values()),flush=True)


def run(dest,build):
    register(dest,build)
    pin=file_digest(dest/'plan.json')
    spec=checked(dest/'plan.json',pin)
    scores=replay_cases(spec,build,pin)
    require(file_digest(dest/'PROTOCOL.md')==spec['design'] and file_digest(dest/'plan.json')==pin)
    lock(dest/'minutes.json',dict(plan=pin,results=scores,**SAFE))


def crosscheck(dest,compiler):
    pin=file_digest(compiler)
    initial=read(dest/'initial.json')
    spec=read(dest/'plan.json')
    require(sha(pack(initial))==spec['initial'] and spec['design']==file_digest(dest/'PROTOCOL.md'))
    history=load(spec,'2026-11-30')
    checks=compare(spec,compiler,history,kinds=KINDS,predicate=signal)
    require(file_digest(compiler)==pin)
    lock(dest/'signals.json',dict(plan=sha(pack(spec)),compiler=pin,checks=checks,mismatches=0,**SAFE))


def verify(dest,compiler):
    pin=file_digest(compiler)
    result=read(dest/'minutes.json')
    spec=checked(dest/'plan.json',result['plan'])
    require(file_digest(dest/'PROTOCOL.md')==spec['design'])
    history=load(spec,'2026-11-30')
    counters,_,records=inspect_runs(result,spec,history,predicate=signal)
    require(len(records)==160)
    signals=read(dest/'signals.json')
    require(signals['plan']==result['plan'] and signals['compiler']==pin and signals['mismatches']==0)
    checks=signals['checks']
    lock(dest/'audit.json',dict(plan=result['plan'],compiler=pin,orders=counters,checks=checks,mismatches=0,**SAFE))


if __name__=='__main__':
    cli=argparse.ArgumentParser()
    cli.add_argument('step',choices=('register','run','crosscheck','verify'))
    cli.add_argument('dest',type=Path)
    cli.add_argument('executable',type=Path)
    opts=cli.parse_args()
    {'register':register,'run':run,'crosscheck':crosscheck,'verify':verify}[opts.step](opts.dest.resolve(),opts.executable.resolve())
