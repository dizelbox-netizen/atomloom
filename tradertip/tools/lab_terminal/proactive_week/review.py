"""Cash, trade and signal reconciliation from a fixed, de-identified snapshot."""
from collections import Counter
import csv
from decimal import Decimal as D
from pathlib import Path
import sys
import json
sys.path.insert(0,str(Path(__file__).resolve().parent))
from weekly_capture import DATA, ensure, write, at, M, START, CUT
HERE=Path(__file__).resolve().parent


def read(name):
    return json.loads((DATA/(name+'.json')).read_bytes())


def classify(r,t):
    if D(r['net'])>=0:
        return 'lock' if r['exit']=='profitLock' else 'formula'
    if t['Signal']: return 'earlier'
    if 'underwater' not in t['Count']: return 'shallow'
    if 'returned' not in t['Count']: return 'noRebound'
    ensure(t['Count'].get('rescue.loss_limit',0)>0,'other refusal')
    return 'limit'


def summarize():
    snapshot=read('trades')
    trades=snapshot['cases']
    decisions,prices,traces=map(read,['decisions','minutes','trace'])
    ensure(snapshot['environment']=='SANDBOX' and not snapshot['openAtCut'] and len(trades)==20,'cohort')
    groups=Counter()
    total=Counter()
    rows=[]
    fee=D('.0005')
    for trade,bars,d,t in zip(trades,prices,decisions,traces,strict=True):
        idx=trade['index']
        opened,closed=map(at,[trade['opened'],trade['closed']])
        ensure(START<=opened<closed<=CUT and t['Minutes']==len(bars),'week')
        buy,sell,fees,net=[D(trade[k]) for k in ('paid','sold','fees','net')]
        qty=trade['qty']
        ensure(sell-buy==D(trade['gross']) and sell-buy-fees==net and abs((buy+sell)*fee-fees)<D('.000001'),'fees')
        ensure([a['stage'] for a in d['attempts']]==['placement_attempt','placement_returned_success']
               and all(a['qty']==qty and a['kind']==trade['exit'] for a in d['attempts']),'submission')
        ensure(d['protectiveCandidates']==int(trade['exit']=='profitLock') and
               d['minutesWithDecision']+len(set(d['withoutMatchingMinute']))==len(bars),'coverage')
        prev=opened
        for end,h,c,v in bars:
            ensure(prev+M<=at(end)<=closed and D(h)>=D(c)>0 and v>0,'minute boundary')
            prev=at(end)
        high=max(D(b[1]) for b in bars)
        above=high*qty*(1-fee)>buy*(1+fee)
        code=classify(trade,t)
        groups[code]+=1
        total[code]+=net
        pct=(high*qty/buy-1)*100
        rows.append(dict(index=idx,day=opened.day,ticker=trade['ticker'],strategy=trade['number'],entry=trade['opened'],
                  exit=trade['closed'],qty=qty,paid=buy,gross=sell-buy,fees=fees,net=net,exitType=trade['exit'],category=code,
                  peakPct=pct.quantize(D('.0001')),highCoversFees=above,minutes=len(bars),sameMinute=d['minutesWithDecision'],
                  cycles=d['decisions'],modelSignal=t['Signal'],modelAt=t['First'].get('signal','')))
    ensure(groups==dict(lock=5,formula=3,earlier=2,noRebound=5,limit=1,shallow=4),'group drift')
    ensure([r['index'] for r in rows if r['category']=='earlier']==[3,11],'incorrect history')
    after=[r for r in rows if at(r['entry'])>at('2026-12-17T17:29:04.007777+03:00')]
    losses=[r for r in rows if r['net']<0]
    below=[r for r in losses if not r['highCoversFees']]
    results=read('defense')['results']
    report=dict(weekNet=sum(total.values()),gross=sum(r['gross'] for r in rows),fees=sum(r['fees'] for r in rows),
                losingNet=sum(r['net'] for r in losses),winners=sum(r['net'] for r in rows if r['net']>0),
                count=dict(groups),net=dict(total),belowFees=len(below),belowNet=sum(r['net'] for r in below),
                afterUpdate=dict(count=len(after),losses=sum(r['net']<0 for r in after),net=sum(r['net'] for r in after)),
                minutes=sum(r['minutes'] for r in rows),matched=sum(r['sameMinute'] for r in rows),
                decisions=sum(r['cycles'] for r in rows),signals=sum(r['signals'] for r in results),
                filled=sum(r['filled'] for r in results),worse=sum(D(r['difference'])<0 for r in results),
                executionAuthorized=False,validatedOOS=False)
    ensure((report['weekNet'],report['losingNet'],report['minutes'],report['matched'],report['decisions'])==
           (D('-3087.036175'),D('-5518.879625'),3920,3667,5434),'week totals')
    ensure(not read('defense')['passed'] and report['worse']==7 and report['filled']==917 and
           report['signals']==2506,'portfolio results')
    return report,rows


def export(dest):
    report,rows=summarize()
    write(dest/'summary.json',report)
    with (dest/'weekly.csv').open('x',encoding='utf-8-sig',newline='') as f:
        writer=csv.DictWriter(f,list(rows[0]),delimiter=';')
        writer.writeheader()
        writer.writerows(rows)
    template=(HERE/'week.html.in').read_text()
    raw=json.dumps(dict(rows=rows,minutes=read('minutes'),checks=[r['withoutMatchingMinute'] for r in read('decisions')]),
                   default=str,separators=(',',':')).replace('<','\\u003c')
    ensure(template.count('__WEEK__')==1,'page')
    with (dest/'index.html').open('x') as f:
        f.write(template.replace('__WEEK__',raw))


if __name__=='__main__':
    export(Path(sys.argv[1]))
