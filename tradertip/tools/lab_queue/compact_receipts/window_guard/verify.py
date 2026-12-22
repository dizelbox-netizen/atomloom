"""Compare original and guarded expressions on identical isolated sessions."""
from collections import Counter,defaultdict
from decimal import Decimal as D
import gzip
import json
import os
from pathlib import Path
import sys

sys.path.insert(0,str(Path(__file__).resolve().parents[4]))
from tools.lab_queue.compact_receipts.window_guard.replay import (
    DATA, GROUPS, SHIFTED, tests, signature, ensure, sha, wire)
from tools.lab_queue.compact_receipts.index_gap.verify import (
    CHECK, PROFIT, SIDES, REGISTRY, coverage, dump)


def receipt(store, number, role, job):
    group, = [k for k,v in GROUPS.items() if role in v]
    path=store/group/(number+'-'+role+'.json.gz')
    obj=json.loads(gzip.decompress(path.read_bytes()))
    raw=obj['output'].encode()
    ensure(obj['input']==signature(job) and sha(raw)==obj['digest'],'Wrong request or receipt')
    ensure(json.loads(raw)['registry']==REGISTRY,'Changed strategy registry')
    (item,digest),=CHECK['saved'](raw)
    ensure(item['Name']==number and len(job['Cases'])==1 and job['Cases'][0]['Name']==number,
           'Strategy mismatch')
    return item,dict(number=number,case=role,request=obj['input'],output=obj['digest'],
                     receipt=digest,withFills=item['SHA'],version=item['Result']['strategyVersionSHA256'])


def audit(row, request, checks, tapes, *, missing=()):
    r=row['Result']
    expected=request['Days'][-1]
    date=expected['day']
    day,=r['days']
    ensure(day['day']==date and len(r['symbols'])==15 and set(r['symbols'])==set(expected['candles'])
           and r['capitalRub']==request['Policy']['CapitalRub']==1000000 and not r['executionAuthorized']
           and not r['validatedOOS'] and len(request['Days'])==request['warmupSessions']+1,'Session mismatch')
    ensure(coverage(r)==0,'Ineligible entry day')
    for fill in row['Fills'] or []:
        ensure(fill['DataSHA256']==expected['candles'][fill['Ticker']] and fill['SourceMinute'][:10]==date
               and fill['Scenario'] in PROFIT and fill['Arm'] in SIDES,'Fill binding')
    for cost in PROFIT:
        for side in SIDES:
            score=day['scenarios'][cost][side]
            if side not in missing:
                ensure(score['state'] in ('COMPLETE','OPEN_POSITION'),'Incomplete session')
                ensure(D(score.get('dividendNetRub',0))==0,'Dividend without opening position')
                CHECK['arm'](row,cost,side,checks,tapes,(1,date,date))
            else:
                ensure(score['state']=='MISSING_DATA' and 'недостаточно доступных наблюдений' in score['reason']
                       and score['entries']==score['closed']==score['residualShares']==0
                       and not any(f['Arm']==side and f['Scenario']==cost for f in row['Fills'] or []),
                       'Unverifiable failed simulation')
    return day


def same_control(old,new):
    for cost in PROFIT:
        def control(row):
            result=row['Result']
            return (result['days'][0]['scenarios'][cost]['unconditional'],result['totals'][cost]['unconditional'],
                    [f for f in row['Fills'] or [] if f['Arm']=='unconditional' and f['Scenario']==cost])
        ensure(control(old)==control(new),'Different unconditional control')


def equivalent(old,new):
    def reduced(row):
        return {k:v for k,v in row['Result'].items() if k not in ('inputSHA256','strategyVersionSHA256')}
    return reduced(old)==reduced(new) and old['Fills']==new['Fills']


def entries(row):
    return sum(int(f['Entry'] and f['Arm']=='formula') for f in row['Fills'] or [])


def complete(day):
    return all(day['scenarios'][p]['formula']['state'] in ('COMPLETE','OPEN_POSITION') for p in PROFIT)


def compare(store, out, partial=False):
    ensure(__debug__,'Assertions required')
    checks=Counter()
    tapes=defaultdict(dict)
    metrics=[]
    proofs=[]
    pending=[]
    for n,jobs in tests().items():
        if partial and any(not (store/g/(n+'-'+r+'.json.gz')).exists() for g,roles in GROUPS.items()
                           for r in roles if r in jobs):
            pending.append(n)
            continue
        ref=json.loads(gzip.decompress((DATA/'windows'/(n+'.json.gz')).read_bytes()))
        (old,_),=CHECK['saved'](ref['output'].encode())
        original=old['Result']['strategyVersionSHA256']
        initial=audit(old,jobs['incident']['Request'],checks,tapes,
                      missing=SIDES if 'reference' in jobs else ('formula',))
        ensure(old['Name']==n and not complete(initial),'Lost incident')
        rows,days={},{}
        for role,job in jobs.items():
            row,proof=receipt(store,n,role,job)
            missing=('formula',) if role=='incident' and n in SHIFTED else ()
            days[role]=audit(row,job['Request'],checks,tapes,missing=missing)
            rows[role]=row
            proofs.append(proof)
        final='repaired' if n in SHIFTED else 'incident'
        prior='before' if n in SHIFTED else 'previous'
        version=rows[final]['Result']['strategyVersionSHA256']
        ensure(original!=version,'Unchanged strategy version')
        if n in SHIFTED:
            ensure(rows['incident']['Result']['strategyVersionSHA256'] not in (version,original),
                   'Shifted formula not versioned')
        for role,record in rows.items():
            if role=='reference':
                ensure(record['Result']['strategyVersionSHA256'] not in (version,original)
                       and entries(record)==0,'Invalid independent benchmark')
                continue
            target=(original if role in ('active','baseline') else
                    rows['incident']['Result']['strategyVersionSHA256'] if role in ('incident','previous') else version)
            ensure(record['Result']['strategyVersionSHA256']==target,'Wrong version for case')
        benchmark=rows.get('reference',old)
        same_control(benchmark,rows['incident'])
        same_control(benchmark,rows[final])
        same_control(rows['baseline'],rows[prior])
        ensure(complete(days['baseline']) and complete(days[prior]),'Invalid comparison day')
        active='active' in jobs
        if active:
            same_control(rows['active'],rows['repeated'])
            ensure(complete(days['active']) and complete(days['repeated']) and entries(rows['active'])>0,
                   'Invalid activity control')
        metrics.append(dict(number=n,incident=initial['day'],previous=days[prior]['day'],
                            firstGuardComplete=complete(days['incident']),shifted=n in SHIFTED,
                            finalComplete=complete(days[final]),incidentBuys=entries(rows[final]),
                            control='separate' if 'reference' in rows else 'original',
                            samePrior=equivalent(rows['baseline'],rows[prior]),
                            activityDate=days['active']['day'] if active else '',
                            oldBuys=entries(rows['active']) if active else '',
                            newBuys=entries(rows['repeated']) if active else '',
                            sameActivity=equivalent(rows['active'],rows['repeated']) if active else '',
                            original=original,version=version))
    ensure(metrics,'No completed comparisons')
    for (day,ticker,pin),obs in sorted(tapes.items()):
        source=CHECK['observations'](CHECK['RAW'],day,ticker,pin)
        for at,candle in obs.items():
            ensure((source[at].opening,source[at].volume)==candle,'Different source price or volume')
    active=[x for x in metrics if x['activityDate']]
    result=dict(checked=len(metrics),pending=pending,initialPass=sum(r['firstGuardComplete'] for r in metrics),
                finalPass=sum(r['finalComplete'] for r in metrics),samePrior=sum(r['samePrior'] for r in metrics),
                incidentBuys=sum(r['incidentBuys'] for r in metrics),activeCases=len(active),
                controlSources=dict(Counter(r['control'] for r in metrics)),
                sameActivity=sum(r['sameActivity'] for r in active),oldBuys=sum(r['oldBuys'] for r in active),
                newBuys=sum(r['newBuys'] for r in active),checks=dict(checks),sourceDays=len(tapes),
                sourceMinutes=sum(len(v) for v in tapes.values()),replays=len(proofs),validatedOOS=False,
                executionAuthorized=False)
    out.mkdir(mode=0o700,exist_ok=False)
    CHECK['write'](out,'windows.csv',metrics)
    dump(out/'proofs.json',proofs)
    dump(out/'results.json',result)
    print(result)


if __name__=='__main__':
    os.umask(0o077)
    compare(Path(sys.argv[1]),Path(sys.argv[2]),'--partial' in sys.argv[3:])
