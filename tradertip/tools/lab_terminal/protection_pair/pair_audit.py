"""Audit orders, trades and cash against pinned minutes and previous research receipts."""
from collections import defaultdict
from copy import deepcopy
import csv
import gzip
import io
import json
from pathlib import Path
import sys
from unittest.mock import patch

sys.path.insert(0,str(Path(__file__).resolve().parent))
from pair_prices import D, DT, MIN, Market, ZERO, check, stamp
from pair_build import DOC, PROTOCOL, MODES, PAUSE, ap, capture, study, trial, verify, workspace

FIXED=capture['DOC']
MATCH=capture['match']['DOC']
MORNING=study.EV/'protection-morning-2026-12-21'
KEYS=('period','delay','cost')


def key(r):
    return r['period'],int(r['delay']),r['cost']


def previous():
    fixed={}
    with gzip.open(FIXED/'positions.csv.gz','rt') as f:
        for x in csv.DictReader(f):
            if x['mode']=='weak':
                k=key(x),x['ticker'],x['opened']
                check(k not in fixed,'duplicate fixed')
                fixed[k]=x
    match=json.loads(gzip.decompress((MATCH/'replay.json.gz').read_bytes()))
    originals={key(x):x for x in match['runs'] if x['mode']=='baseline'}
    check(len(fixed)==3216 and len(originals)==8 and match['selection']==trial.ASSIGNMENTS,'prior runs')
    with (MORNING/'accounts.csv').open() as f:
        historical={key(r):r for r in csv.DictReader(f) if r['mode']=='baseline'}
    terms=gzip.decompress((FIXED/'terms.json.gz').read_bytes())
    check(study.sha(terms)=='337e3d4bbd2d3eaa05eeaf7fea79562135939a8a2079517172bb6346f3403a5d','terms')
    return fixed,originals,historical,json.loads(terms)


def table(rows):
    fp=io.StringIO(newline='')
    writer=csv.DictWriter(fp,fieldnames=list(rows[0]),lineterminator='\n')
    writer.writeheader()
    writer.writerows(rows)
    return fp.getvalue().encode()


def archive(rows):
    return gzip.compress(table(rows),mtime=0)


def audit_run(header,run,ref,sel,pins,market):
    part,delay,cost=key(header)
    arm=ap.a.ledger.arm(run,cost)
    signals=[]
    stats,positions=ap.verify_trace(run,part,'active',cost,pins,signals)
    with patch.object(ap.v,'reason',ap.reason),patch.object(ap.a.ledger,'analyze',return_value=(stats,positions)):
        account,trades=ap.v.compare('active',part,run,ref,cost,sel,pins,market.terms)
    check(account['sessions']==len(market.days) and account['errors']==account['unavailable']==0,'coverage')
    check(account['entries']==len(positions) and account['closed']==len(trades),'ledger')
    groups=[]
    for f in arm['Fills']:
        if f['Entry']:
            groups.append([])
        groups[-1].append(f)
    equity=D(1000000)
    result=[]
    for group in groups:
        b=group[0]
        s,q,rule=b['Ticker'],b['Shares'],b['strategyID']
        opened=b['KnownAt']
        check(equity==D(b['EntryOrder']['EquityRub']),'opening equity or dividend')
        sales=[(int(DT.fromisoformat(f['KnownAt']).timestamp()),f['Shares'],D(f['Price']),
                D(f['CommissionRub']),D(f['RealizedNetRub'])) for f in group[1:]]
        left=q-sum(x[1] for x in sales)
        check(left==0 or (left==q and group is groups[-1]),'unexpected open balance')
        mark=market.residual(s,left,D(b['Price']))[1] if left else ZERO
        net=sum((x[4] for x in sales),ZERO)
        equity+=net+mark
        result.append(dict(**header,ticker=s,strategy=rule,opened=opened,entry=b['Price'],shares=q,
                           decision=(DT.fromisoformat(b['EligibleAt'])-market.lag).isoformat(),
                           closed=group[-1]['KnownAt'] if not left else '',parts=len(sales),net=net,
                           mark=mark,total=net+mark,sales=sales))
    check(equity-1000000==D(account['net']) and sum(x['net'] for x in result)==D(account['closedRub']),'cash balance')
    row=dict(**header,**{k:account[k] for k in ('sessions','checks','orders','entries','closed','protected','winners',
            'gross','executionCosts','closedRub','net','drawdownPct','residualShares')},
            withoutFiveDays=arm['Formula']['WithoutBestFiveRub'])
    return row,result,signals


def compare_pair(b,p,signals,market,prior,orders):
    s,opened,q=b['ticker'],DT.fromisoformat(b['opened']),b['shares']
    check((s,int(b['strategy']),int(opened.timestamp()),q,D(b['entry']))==
          (p['Symbol'],p['Number'],p['Opened'],p['Shares'],D(p['Entry'])),'paired entry')
    check(prior is None or prior['strategy']==b['strategy'] and prior['ticker']==s and prior['opened']==b['opened']
          and int(prior['shares'])==q and D(prior['entryPrice'])==D(b['entry']) and
          D(prior['originalNet'])==b['total'] and prior['originalClose']==b['closed']
          and int(prior['originalParts'])==b['parts'],'fixed baseline')
    executed=b.pop('sales')
    sales,mark,total=market.position(p)
    previous=opened
    state,kind='none',''
    for n,signal in enumerate(signals,1):
        obs=market.attempt(s,opened,q,signal)
        check(DT.fromisoformat(obs['signal'])>=previous and state!='filled','overlapping attempts')
        previous=DT.fromisoformat(obs['resolved'])
        if obs['reason']=='filled':
            state,kind='filled',obs['kind']
            check(len(executed)==1 and executed[0][:3]==(int(previous.timestamp()),q,obs['price']),'protected sale')
        else:
            state='expired'
        orders.append(dict(**{k:b[k] for k in KEYS},ticker=s,strategy=b['strategy'],opened=b['opened'],
                           shares=q,attempt=n,**obs))
    if not signals:
        check(executed==sales and mark==b['mark'] and total==b['total'],'unaffected position changed')
    end=stamp(sales[-1][0]).isoformat() if sales and not p['Left'] else ''
    return dict(**b,state=state,kind=kind,attempts=len(signals),formulaChecks=p['Checks'],
                formulaAt=stamp(p['Decision']).isoformat() if p['Decision'] else '',
                formulaClosed=end,formulaParts=len(sales),formulaLeft=p['Left'],formulaMark=mark,
                formulaTotal=total,sameSales=int(sales==executed),benefit=b['total']-total)


def check_pause(ref,run,cost,rows):
    def moments(r):
        book=r['EntryBudgetCounts'][cost]['formula']['Retry']
        for item in book['Checks'] or []:
            yield stamp(item['At']).isoformat(),item
        for item in book['Decisions'] or []:
            yield item['At'],item
    waits=[]
    for row in rows:
        start,end=row['closed'],row['formulaClosed']
        if start and (not end or end>start):
            waits.append((start,end))
    check(waits,'no interval')
    first=waits[0][0]
    check([(t,m) for t,m in moments(ref) if t<first]==[(t,m) for t,m in moments(run) if t<first],
          'unexpected checks before first pause')
    for r in rows:
        check(not any(lo<=r['decision'] and (not hi or r['decision']<hi) for lo,hi in waits),'entry while waiting')
    for t,_ in moments(run):
        check(not any(lo<=t and (not hi or t<hi) for lo,hi in waits),'candidate while waiting')
    def prior_fills(r):
        return [f for f in ap.a.ledger.arm(r,cost)['Fills'] if f['KnownAt']<=first]
    check(prior_fills(ref)==prior_fills(run),'different opening trades')


def capture_data(work,mode):
    check(__debug__ and study.file_digest(DOC/'PROTOCOL.md')==PROTOCOL,'protocol')
    receipts=verify(work,mode,mode)
    check(receipts==verify(work,mode,mode+'_again'),'different repeats')
    fixed,old,historical,terms=previous()
    cases,manifest=trial.plan(work/'compare')
    sel=cases['control']
    check(manifest['selection']['control']==trial.ASSIGNMENTS and len(set(study.st.pairs(sel)))==93,'roster')
    positions,orders,accounts,records=[],[],[],[]
    for part,receipt in zip(study.sim.PERIODS,receipts,strict=True):
        pins=ap.a.ledger.minute_pins(part,sel)
        base=study.fetch(work/'baseline',trial.ASSIGNMENTS,part)
        check(base['sha']==trial.CONTROL[part],'changed baseline')
        alternative=study.fetch(work/mode,trial.ASSIGNMENTS,part)['data']
        check(alternative['Policy']==base['data']['Policy'],'different assumptions')
        records.append(dict(period=part,baseline=base['sha'],result=receipt,repeat=receipt))
        body=base['data'] if mode=='paired' else alternative
        clean=deepcopy(body)
        for r in clean['Runs']:
            check(r['ReplayBudget'].pop('Pullback')=='limit' and r['ReplayBudget'].pop('Retry')=='active','policy')
            if mode=='pause':
                for c in study.sim.COSTS:
                    r['EntryBudgetCounts'][c]['formula']['Trace'].pop('Pairs')
        ap.a.ledger.audit(clean,sel,part)
        for run,ref,alt in zip(body['Runs'],base['data']['Runs'],alternative['Runs'],strict=True):
            check(run['Delay']==ref['Delay']==alt['Delay'],'lag')
            for cost in study.sim.COSTS:
                header=dict(period=part,delay=run['Delay'],cost=cost)
                days=sorted(t for t in terms if run['From']<=t<=run['Through'])
                check(len(days)==(171 if part=='late' else 106),'session count')
                m=Market(days,run['Delay'],cost,lambda t,d:ap.pl.tape(t,d,pins[d][t]),terms)
                summary,buys,signals=audit_run(header,run,ref,sel,pins,m)
                accounts.append(summary)
                if mode=='paired':
                    k=key(header)
                    reference=old.pop(k)
                    prior=historical.pop(k)
                    arm=ap.a.ledger.arm(ref,cost)
                    check(reference['pin']==base['sha'] and D(reference['total'])==D(summary['net']),'match receipt')
                    check(all(D(summary[f])==D(prior[f]) for f in ('entries','closed','protected','net','closedRub','drawdownPct')),'morning receipt')
                    check([{z:f[z] for z in capture['match']['SAVE']} for f in arm['Fills']]==reference['fills'],'prior fills')
                    grouped=defaultdict(list)
                    for sig,saved in zip(signals,reference['signals'],strict=True):
                        check({z:sig[z] for z in saved}==saved,'prior attempt')
                        grouped[sig['ticker'],sig['opened']].append(sig)
                    pairs=alt['EntryBudgetCounts'][cost]['formula']['Trace']['Pairs']
                    for b,p in zip(buys,pairs,strict=True):
                        loc=b['ticker'],b['opened']
                        positions.append(compare_pair(b,p,grouped.pop(loc,[]),m,fixed.pop((k,*loc)),orders))
                    check(not grouped,'unbound attempts')
                elif mode=='pause':
                    grouped=defaultdict(list)
                    for sig in signals:
                        grouped[sig['ticker'],sig['opened']].append(sig)
                    pairs=alt['EntryBudgetCounts'][cost]['formula']['Trace']['Pairs']
                    group=[]
                    for b,p in zip(buys,pairs,strict=True):
                        loc=b['ticker'],b['opened']
                        group.append(compare_pair(b,p,grouped.pop(loc,[]),m,None,orders))
                    check(not grouped,'unexpected attempts')
                    check_pause(ref,run,cost,group)
                    positions.extend(group)
                else:
                    check(not signals and not summary['protected'],'unexpected protection')
                    for b in buys:
                        b.pop('sales')
                        positions.append(b)
                print('Сверено',mode,part,run['Delay'],cost,len(buys),flush=True)
    if mode=='paired':
        check(not old and not fixed and not historical and len(positions)==3216,'incomplete baseline')
    info=dict(protocol=PROTOCOL,mode=mode,selection=trial.ASSIGNMENTS,receipts=records,
              executable=study.file_digest(work/(mode+'_bin')/'reentry'),executionAuthorized=False,installed=False,validatedOOS=False)
    if mode=='pause':
        check(study.file_digest(DOC/'PAUSE.md')==PAUSE,'pause protocol')
        info['pause']=PAUSE
    outputs={mode+'.csv.gz':archive(positions),mode+'-accounts.csv':table(accounts),mode+'.json':study.pack(info)}
    if orders:
        outputs['pause-attempts.csv.gz' if mode=='pause' else 'attempts.csv.gz']=archive(orders)
    return outputs


def write(data,save):
    for name,content in data.items():
        if save:
            with (DOC/name).open('xb') as out:
                out.write(content)
        else:
            check((DOC/name).read_bytes()==content,'receipt drift '+name)


if __name__=='__main__':
    check(sys.argv[1:] in ([m]+flag for m in MODES for flag in ([],['--save'])),'arguments')
    write(capture_data(workspace(),sys.argv[1]),len(sys.argv)>2)
