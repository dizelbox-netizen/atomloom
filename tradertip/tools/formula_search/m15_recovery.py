"""Offline M15 recovery study, shared account, no registration or broker access."""
import argparse
import json
import os
from pathlib import Path
from decimal import Decimal

from search import (CAL, DIVIDENDS, PERIODS, ROOT, SEED, STATE, file_digest,
                    offline, pack, replay, save, sha)
from ranking import summarize
from session import replay_scope


def rules():
    # Each threshold is fixed before the overnight and late-period replays.
    drop = ('bars.close <= lag(bars.close,8) * 0.984 and '
            'lag(bars.close,8)-bars.close >= 3*lag(sma(bars.high-bars.low,32),1)')
    # Express booleans in numeric lag windows explicitly.
    first = f'({drop}) and lag(when({drop},1,0),1) == 0'
    confirm = (f'lag(when({first},1,0),1)>0 and bars.close>bars.open and '
               'lag(bars.close,1) <= lag((bars.high+bars.low)/2,1) and '
               'bars.close>lag((bars.high+bars.low)/2,1)')
    volume = 'lag(bars.volume,1)>=1.5*lag(median(bars.volume,32),2)'
    trend = 'lag(sma(bars.close,32),9)>lag(sma(bars.close,128),9)'
    leave = ('position.net_return <= -0.012 or (position.net_return >= 0.007 and '
             'bars.close < lag(low(bars.low,2),1)) or position.age_seconds >= 86400')
    hours = 'clock.hour_msk*60+clock.minute_msk>=645 and clock.hour_msk*60+clock.minute_msk<=990'
    arms = (('drop', first), ('recovery', confirm), ('volume', confirm+' and '+volume),
            ('trend', confirm+' and '+trend))
    return {tag: (hours+' and '+entry, leave) for tag, entry in arms}


def universe():
    shared = None
    for period in PERIODS:
        calendar = json.loads((CAL / f'{period}-130.json').read_bytes())
        days = calendar['warmupDays'] + calendar['days']
        if calendar['executionAuthorized'] or calendar['validatedOOS'] or len(days)!=len(set(days)):
            raise ValueError('Research calendars required')
        tape = json.loads((CAL / f'inputs-{period}.json').read_bytes())['candles']
        tickers = set.intersection(*(set(tape[d]) for d in days))
        shared = tickers if shared is None else shared & tickers
    if len(shared) != 19:
        raise ValueError('Unexpected coverage')
    return sorted(shared)


def prepare():
    seed = json.loads(SEED.read_bytes())
    if seed['environment']!='SANDBOX' or seed['maxOrderShare']!=.05 or seed['trading']['short'] or seed['longCapacity']['limit']!=1:
        raise ValueError('Unexpected research account')
    symbols = universe()
    template, = [s['rules'] for s in seed['strategies'] if s['number']==103]
    selections = {}
    for i,(tag,(entry,leave)) in enumerate(rules().items(),1):
        formula = dict(template, universeFormula='bars(15,'+','.join(map(json.dumps,symbols))+')',
                       entryFormula=entry, exitFormula=leave)
        compiled = json.loads(offline('formula',stdin=pack(dict(op='compile',rules=formula))+b'\n'))
        if 'result' not in compiled:
            raise ValueError(compiled)
        result=compiled['result']
        if result['minutes']!=15 or sorted(result['symbols'])!=symbols:
            raise ValueError('Unexpected routing')
        rule=dict(number=981510000+i,title='M15 · восстановление · '+tag,
                  rules=formula,version=result['strategyVersionSHA256'],modes=dict.fromkeys(symbols,'long'))
        selections[tag]=dict(seed,strategies=[rule],tickers=symbols)
    return selections


def run(work):
    if work.is_relative_to(ROOT) or not work.is_dir():
        raise ValueError('Use a fresh private working directory outside the repository')
    os.umask(0o077)
    selection=prepare()
    binaries=STATE/'comparison/bin'
    inputs=[CAL/f'{p}-130.json' for p in PERIODS]+[CAL/f'inputs-{p}.json' for p in PERIODS]
    def pins():
        return {str(p.relative_to(ROOT)):file_digest(p) for p in [*inputs,SEED,binaries/'replay',STATE/'bin/formula',Path(__file__).resolve()]}
    spec=dict(inputs=pins(),dividends=DIVIDENDS,executionAuthorized=False,validatedOOS=False,
              universe=universe(),selection={tag:sha(pack(sel)) for tag,sel in selection.items()},
              rules={tag:sel['strategies'][0] for tag,sel in selection.items()})
    key = sha(pack(spec))
    dest=work/key
    dest.mkdir(exist_ok=True)
    save(dest/'plan.json',spec)
    print('plan',key,flush=True)
    report={}
    with replay_scope():
        for tag,sel in selection.items():
            trials=[]
            for period in PERIODS:
                receipt=replay(dest,sel,period,engines=binaries)
                for r in receipt['Runs']:
                    f=r['Formula']
                    if Decimal(f['ClosedGrossRub'])-Decimal(f['ClosedExecutionCostRub'])!=Decimal(f['ClosedNetRub']):
                        raise ValueError('P&L inconsistency')
                    print(tag,period,r['Delay'],f['Closed'],f['Covered'],f['NetRub'],flush=True)
                trials.append(receipt)
            report[tag]=summarize(trials)
    if pins()!=spec['inputs']:
        raise ValueError('Inputs changed')
    save(dest/'results.json',dict(plan=key,executionAuthorized=False,validatedOOS=False,arms=report))
    print('completed',key,flush=True)


if __name__=='__main__':
    parser=argparse.ArgumentParser(description=__doc__)
    parser.add_argument('work',type=Path)
    run(parser.parse_args().work.resolve())
