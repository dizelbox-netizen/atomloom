"""Independently compare the two portfolio runs including the incremental downside signals."""
from copy import deepcopy
from decimal import Decimal as D
import inspect
from pathlib import Path
import sys
from unittest.mock import patch

sys.path.insert(0,str(Path(__file__).resolve().parent))
from experiment import EV, trial, fetch, CONTROL, read, sim, file_digest, ensure, replace
from weekly_capture import write
from verify_clock import ap, concentration


def verifier():
    # Retain the previous price, volume, execution, priority, expiry and fee checks.
    # Add the criteria for the one new type of signal before the rebound checks.
    ensure(file_digest(Path(ap.__file__))=='23f90fb0618f2d917aa6f5a9fb693d31e35fcbde911dd7e3ea991a19d5783532',
           'validator drift')
    src=replace(inspect.getsource(ap.verify_trace),"if kind=='cushion_exit':","""if kind=='persistent_exit':
                assert name=='active' and ext['Negative']>=10 and ext['Low']<=e['Entry']*.995+1e-8
                assert ext['Top']+1e-8 < .8*e['Entry']+.2*ext['Low']
                assert at-10*minute>=pl.stamp(k[1])
                for minutes in range(1,11):
                    bar=candle(t,at-minutes*minute)
                    assert bar[4]>0 and bar[3]<=e['Entry']*.995+1e-8
                    assert price(bar[3],tick)*(1-fee)/entry-1-fee<=M('-.005')+M('1e-12')
            elif kind=='cushion_exit':""")
    context=vars(ap).copy()
    exec(compile(src,'<pinned portfolio audit>','exec'),context)
    return context['verify_trace']


def check(work):
    ensure(__debug__ and work.parent==Path('/private/tmp') and work.name.startswith('tt-decline.'),'private data')
    cases,manifest=trial.plan(work/'compare')
    sel=cases['control']
    pin=manifest['selection']['control']
    terms=ap.a.load_terms(work/'compare/terms',sel)
    audit=verifier()
    results=[]
    for part in sim.PERIODS:
        pins=ap.a.ledger.minute_pins(part,sel)
        base=fetch(work/'baseline',pin,part)
        rec=fetch(work/'defense',pin,part)
        repeat=fetch(work/'repeat',pin,part)
        ensure(base['sha']==CONTROL[part] and rec==repeat and
               all(read(work/p/(pin+'.selection.json'))==sel for p in ('baseline','defense','repeat')) and
               base['data']['Policy']==rec['data']['Policy'],'unmatched control or repeat')
        pair={}
        for label,record,again in [('baseline',base,base),('defense',rec,repeat)]:
            clean=deepcopy(record['data'])
            for run in clean['Runs']:
                ensure(run['ReplayBudget'].pop('Pullback')=='limit' and run['ReplayBudget'].pop('Retry')=='active','policy')
            ap.a.ledger.audit(clean,sel,part)
            for run,ref in zip(record['data']['Runs'],again['data']['Runs'],strict=True):
                for cost in sim.COSTS:
                    signals=[]
                    count,positions=audit(run,part,'active',cost,pins,signals)
                    with patch.object(ap.v,'reason',ap.reason),patch.object(ap.a.ledger,'analyze',return_value=(count,positions)):
                        row,trades=ap.v.compare('active',part,run,ref,cost,sel,pins,terms)
                    ensure(row['sessions']==(171 if part=='late' else 106) and
                           row['errors']==row['unavailable']==0 and row['closed']==len(trades),'ledger coverage')
                    concentration(ap.a.ledger.arm(run,cost),row,trades)
                    cuts=[s for s in signals if s['kind']=='persistent_exit']
                    fills=sum(s['result']=='filled' for s in cuts)
                    ensure((label!='baseline' or not cuts) and all(s['result'] in ('filled','expired') for s in cuts),'orders')
                    key=run['Delay'],cost
                    if label=='baseline':
                        pair[key]=row
                        continue
                    old=pair[key]
                    results.append(dict(period=part,delay=key[0],cost=cost,signals=len(cuts),filled=fills,
                        original=old['net'],defense=row['net'],difference=D(row['net'])-D(old['net']),
                        closedDifference=D(row['closedRub'])-D(old['closedRub']),
                        oldDrawdown=old['drawdownPct'],drawdown=row['drawdownPct'],
                        trades=row['closed'],oldTrades=old['closed'],sha=rec['sha'],baselineSHA=base['sha']))
        print('verified',part,flush=True)
    ensure(len(results)==8,'incomplete study')
    passed=all(r['difference']>=0 and r['closedDifference']>=0 and D(str(r['drawdown']))<=D(str(r['oldDrawdown'])) for r in results)
    return dict(results=results,selection=pin,passed=passed,executionAuthorized=False,validatedOOS=False)


if __name__=='__main__':
    write(Path(sys.argv[2]),check(Path(sys.argv[1]).resolve()))
