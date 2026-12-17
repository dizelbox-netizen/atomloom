"""D1 shock study. Prepare a pinned plan and replay it on the shared-account engines only."""
import argparse
from concurrent.futures import ThreadPoolExecutor
import json
from pathlib import Path

from expanded import (SAFE, HOME, ROOT, PERIODS, settings, source, covered, dates, checked,
                      file_digest, read, save, pack, sha, offline, replay_scope, execute)
from expanded_service import approved
from entry_study import arm, receipt
from entry_report import row, require
from entry_selection import COSTS
from ranking import summarize


SYMBOLS='AFLT ALRS CHMF GAZP GMKN LKOH MAGN MGNT MOEX MTSS NLMK NVTK PHOR PLZL ROSN SBER SBERP SNGS SNGSP TATN VTBR'.split()
KIND=('fixed','scaled','recovery','volume')
REGISTRY='b96aa651c6e070e2fd7f5cf3f7c0660592e60f822b29067538c8cf7387454bd5'
WINDOWS={'first':('2017-01-01','2021-12-31'),'second':('2022-01-01','2025-12-31')}
EVIDENCE=ROOT/'docs/ui-audit/evidence'
HISTORY=EVIDENCE/'t3915-2026-12-16'
TERMS=ROOT/'data/archive/lab-minute-panel/terms'


def formula(kind,tickers):
    if kind not in KIND or not tickers or len(set(tickers))!=len(tickers):
        raise ValueError('invalid daily scenario')
    tests=['bars.close < bars.open']
    if kind=='fixed':
        tests+=['bars.low <= bars.open * 0.98']
    else:
        tests+=['bars.low <= bars.open * 0.985',
                'bars.open - bars.low >= 1.5 * lag(sma(bars.high - bars.low, 20), 1)']
    if kind in ('recovery','volume'):
        tests+=['bars.close >= (bars.open + bars.low) / 2']
    if kind=='volume':
        tests+=['bars.volume >= 1.5 * lag(sma(bars.volume, 20), 1)']
    return dict(universeFormula='bars(1440, '+', '.join(json.dumps(t) for t in tickers)+')',
                entryFormula='signal(when('+' and '.join(tests)+', 1, 0))',
                exitFormula=('position.net_return >= 0.025 or position.net_return <= -0.025 or '
                             'lag(event_stamp(bars.close), 2) >= event_stamp(position.age_seconds) - position.age_seconds'),
                atomRegistrySHA256=REGISTRY)


def signal(kind,bars,i):
    """Independent reference. No use of the following open or the signal day's volatility."""
    if i<20 or i>=len(bars) or kind not in KIND:
        raise ValueError('invalid history or signal')
    b=bars[i]
    if b['c']>=b['o']:
        return False
    if kind=='fixed':
        return b['l']<=b['o']*.98
    avg=sum(x['h']-x['l'] for x in bars[i-20:i])/20
    if b['l']>b['o']*.985 or b['o']-b['l']<avg*1.5:
        return False
    if kind=='scaled':
        return True
    if b['c']<(b['o']+b['l'])/2:
        return False
    return kind=='recovery' or b['v']>=1.5*(sum(x['v'] for x in bars[i-20:i])/20)


def protocol(dest,build):
    setup=approved()
    engines,snap,manifest=settings(setup['config'])
    meta=read(build/'study-build.json')
    require(meta['release']==snap['release'] and file_digest(build/'study')==meta['program']
            and not (build/'study').is_symlink() and all(meta[k] is False for k in SAFE))
    require(snap['selection']['maxOrderShare']==.05 and snap['selection']['longCapacity']=={'limit':1}
            and snap['selection']['trading']['short'] is False)
    stocks=set(source()[2]['symbols'])
    require(all(t in stocks or covered(manifest,t,dates(False)) for t in SYMBOLS))
    hist=read(HISTORY/'historical.json')
    h={t:hist['tickers'][t]['sha256'] for t in SYMBOLS}
    require(hist['verified'] and all(file_digest(ROOT/'data/quant/history'/(t+'.json'))==pin for t,pin in h.items()))
    plan={}
    for order,tickers in [('alphabetical',SYMBOLS),('reverse',SYMBOLS[::-1])]:
        for idx,kind in enumerate(KIND):
            rules=formula(kind,tickers)
            verified=json.loads(offline(str(engines/'requirements'),stdin=pack(rules)))
            require(verified['history']<=30)
            rule=dict(number=991610000+idx,rules=rules,version=verified['version'],modes=dict.fromkeys(tickers,'long'))
            plan[kind+'-'+order]=dict(snap['selection'],strategies=[rule],tickers=tickers,recentCalendar=False,
                        extraCoverage=setup['config']['manifest'],extendedWarmup=30,expandedDaily=manifest['DailySHA256'])
    return dict(config=setup,build=meta,selections=plan,windows=WINDOWS,history=h,terms=manifest['DailySHA256'],
                design=file_digest(dest/'PROTOCOL.md'),dataKind='PREVIOUSLY_VIEWED_HISTORY',**SAFE)


def register(dest,build):
    spec=protocol(dest,build)
    file=dest/'plan.json'
    if file.exists():
        require(file_digest(file)==sha(pack(spec)))
    else:
        save(file,spec)
    print('locked',file_digest(file),len(spec['selections']),flush=True)


def study(dest,build):
    pin=file_digest(dest/'plan.json')
    spec=checked(dest/'plan.json',pin)
    require(sha(pack(protocol(dest,build)))==pin)
    results=replay_cases(spec,build,pin)
    require(sha(pack(protocol(dest,build)))==pin)
    save(dest/'minutes.json',dict(plan=pin,results=results,**SAFE))


def replay_cases(spec,build,pin):
    require(sha(pack(spec))==pin and spec['config']==approved())
    require(file_digest(build/'study')==spec['build']['program'])
    engines,_,_=settings(spec['config']['config'])
    folder=HOME/'daily-shock'/pin
    require(not folder.is_symlink() and not folder.parent.is_symlink())
    def evaluate(entry):
        name,sel=entry
        runs=[]
        for period in PERIODS:
            original=execute(folder/'control',sel,period,engines=engines)
            observed=receipt(folder,build/'study',spec['build']['program'],sel,period,original)
            require(observed['D1Mode']=='mixed' and observed['Policy']['dailyHistorySessions']>=
                    (3 if name.startswith('fixed-') else 21))
            runs.append(observed)
        summaries={}
        for c in COSTS:
            results=summarize([dict(Runs=[arm(r,c) for r in rec['Runs']]) for rec in runs],joint=True)
            for rec in runs:
                for r in rec['Runs']:
                    m=row(r,sel,c)
                    score=results['metrics'][r['Period']+str(r['Delay'])]
                    require(m['net']==float(score['NetRub']) and m['closed']==score['Closed'])
                    require(all(t[2][11:]=='10:05' for t in m['trades']))
                    score.update({k:v for k,v in m.items() if k!='trades'})
                    score['tradesSHA256']=sha(pack(m['trades']))
            summaries[c]=results
        print(name,[(key,[round(r['net']) for r in val['metrics'].values()]) for key,val in summaries.items()],flush=True)
        return name,dict(scores=summaries,pins=[sha(pack(r)) for r in runs])
    with replay_scope(),ThreadPoolExecutor(max_workers=2) as pool:
        results=dict(pool.map(evaluate,spec['selections'].items()))
    require(spec['config']==approved())
    return results


if __name__=='__main__':
    p=argparse.ArgumentParser()
    p.add_argument('action',choices=['register','replay'])
    p.add_argument('dest',type=Path)
    p.add_argument('build',type=Path)
    args=p.parse_args()
    (register if args.action=='register' else study)(args.dest.resolve(),args.build.resolve())
