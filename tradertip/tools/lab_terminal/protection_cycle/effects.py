"""Audit the first divergence when none of the extra orders filled."""
from collections import defaultdict
from datetime import timedelta
from decimal import Decimal as D
import audit_defense as audit
import experiment as study
from experiment import ensure


def divergence(work, summary):
    sample, = [r for r in summary['results'] if r['signals'] and not r['filled'] and D(r['difference'])!=0]
    period,delay,cost = sample['period'],sample['delay'],sample['cost']
    ensure((period,delay,cost)==('late',5,'base'),'unexpected comparison')
    old,new = [],[]
    days=defaultdict(D)
    events=[]
    for label,fills,direction in [('baseline',old,-1),('defense',new,1)]:
        record=study.fetch(work/label,summary['selection'],period)
        ensure(record['sha']==sample['baselineSHA' if label=='baseline' else 'sha'],'receipt')
        row, = [r for r in record['data']['Runs'] if r['Delay']==delay]
        fills.extend(audit.ap.a.ledger.arm(row,cost)['Fills'])
        events.append(row['EntryBudgetCounts'][cost]['formula']['Trace'])
        for f in fills:
            days[f['KnownAt'][:10]]+=direction*D(f['RealizedNetRub'])
    ensure(sum(days.values())==D(sample['closedDifference']),'closed difference')
    i=next(n for n,(a,b) in enumerate(zip(old,new)) if a!=b)
    entry=old[i-1]
    ensure(i>=1 and entry['Entry'] and entry==new[i-1] and all(not f['Entry'] and
           all(f[k]==entry[k] for k in ('Ticker','Shares','strategyID')) for f in (old[i],new[i])),'unmatched divergence')
    day=entry['KnownAt'][:10]
    ticker=entry['Ticker']
    def track(trace):
        return [x for x in trace['Events'] if x['Ticker']==ticker and x['Opened']==entry['KnownAt']]
    before,after=map(track,events)
    original, = before
    stamp=audit.ap.pl.stamp
    minute=timedelta(minutes=1)
    place,expiry=after[:2]
    def kind(trace,x):
        item,=[v for v in trace['Extra'] if v['Ticker']==ticker and v['At']==x['At']]
        return item
    prior=kind(events[0],original)
    extra=kind(events[1],place)
    start,end,normal=[stamp(x['At']) for x in (place,expiry,original)]
    ensure(original['Action']==place['Action']=='signal' and expiry['Action']=='expired' and
           end-start==(delay+1)*minute and end<normal and prior['Kind']=='rebound_exit' and
           extra['Kind']=='partial_recovery_exit' and prior['Low']==extra['Low'],'signal timeline')
    selection=study.trial.plan(work/'compare')[0]['control']
    pins=audit.ap.a.ledger.minute_pins(period,selection)
    tape=audit.ap.pl.tape(ticker,day,pins[day][ticker])
    prices=[D(str(v[3])) for k,v in tape.items() if end<=stamp(k)+minute<=normal and v[4]>0]
    threshold=D(entry['Price'])*D('.995')
    ensure(len(prices)==int((normal-end)/minute)+1 and min(prices)>threshold>D(str(prior['Low'])),'low basis')
    ensure(stamp(old[i]['KnownAt'])==normal+(delay+1)*minute and
           stamp(old[i+1]['KnownAt'])<stamp(new[i]['KnownAt']) and old[i+1]['Entry'],'capital occupancy')
    def flow(fills):
        return [{k:f[k] for k in ('Ticker','strategyID','Entry','KnownAt','Shares','Price','RealizedNetRub')}
                for f in fills[i-1:] if f['KnownAt'][:10]==day]
    return dict(period=period,delay=delay,cost=cost,additionalSignals=sample['signals'],additionalFills=sample['filled'],
                identicalFillsBefore=i,firstSignal=place['At'],expired=expiry['At'],priorLow=prior['Low'],
                originalSignal=original['At'],threshold=threshold,lowAfterExpiry=min(prices),
                baseline=flow(old),changed=flow(new),day=day,dayClosedDifference=days[day],
                affectedCloseDates=sum(v!=0 for v in days.values()),closedDifference=sum(days.values()),
                executionAuthorized=False)
