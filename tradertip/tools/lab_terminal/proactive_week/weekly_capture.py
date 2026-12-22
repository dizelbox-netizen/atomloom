"""Sanitized sample of settled Laboratory buys, broker-confirmed cash and closed minutes only."""
import csv
from datetime import timedelta
from decimal import Decimal as D
import json
from pathlib import Path
import sys

ROOT = Path(__file__).resolve().parents[3]
sys.path.insert(0, str(ROOT))
from tools.lab_terminal.decision_audit.audit import at, cash, check_journal, ensure, get, source

RELEASE = ROOT/'data/sandbox-tests/SFB1/pilot-20261118/dashboard-release'
DATA = ROOT/'docs/ui-audit/evidence/proactive-week-2026-12-20'
TICK = {'OZON':D('.5'),'VKCO':D('.05'),'LKOH':D('.5'),'MAGN':D('.005')}
START = at('2026-12-14T00:00:00+03:00')
CUT = at('2026-12-20T15:32:12.250908+03:00')
M = timedelta(minutes=1)


def write(out,obj):
    with out.open('x') as f:
        json.dump(obj,f,ensure_ascii=False,indent=2,default=str)
        f.write('\n')


def minutes(name,opened,closed):
    rows = []
    for i in range((closed.date()-opened.date()).days+1):
        date = opened.date()+timedelta(days=i)
        f = ROOT/'ai_strategy_data/raw'/date.strftime('%Y/%m/%d')/(name+'.txt')
        ensure(f.resolve()==f,'redirected candle file')
        for line in f.read_text(encoding='utf-8-sig').splitlines():
            stamp,o,h,l,c,v,meta=line.split('\t')
            t=at(stamp)
            if t<opened or t+M>closed: continue
            ensure(t.second==t.microsecond==0 and t.date()==date and meta.startswith('@raw:') and
                   json.loads(meta[5:])==dict(schema='raw_ohlcv_shares_v2',intervalMinutes=1),'minute metadata')
            o,h,l,c,v=map(D,(o,h,l,c,v))
            ensure(0<l<=min(o,c)<=max(o,c)<=h and v>=0 and v==int(v),'invalid bar')
            if not v: continue
            ensure(not rows or t>=at(rows[-1][0]),'unordered minutes')
            rows.append([(t+M).isoformat(),str(h),str(c),int(v)])
    ensure(rows,'no complete minutes')
    return rows


def snapshot(previous):
    prior=json.loads((previous/'summary.json').read_bytes())
    ensure(at(prior['checked'])==CUT and prior['environment']=='SANDBOX' and not prior['openPositions']
           and prior['source']==source(),'changed snapshot')
    active=list(csv.DictReader((previous/'closures.csv').read_text(encoding='utf-8-sig').splitlines(),delimiter=';'))
    trades=get('analytics/trades')
    check_journal(trades,get('analytics?group=strategy'))
    week=[t for t in trades if START<=at(t['entryTime'])<=at(t['exitTime'])<=CUT]
    qa=[t for t in week if t['strategy'].startswith('Sandbox QA ')]
    book=sorted([t for t in week if t not in qa],key=lambda t:at(t['entryTime']))
    ensure(len(book)==len(active)==20 and len(qa)==5,'unexpected cohort')
    cases=[]
    for n,(t,r) in enumerate(zip(book,active,strict=True),1):
        entry,exit=map(at,(t['entryTime'],t['exitTime']))
        origin=t['entryDecision']['strategyOrigin']
        link=t['strategyLink']
        flow=t['cashFlow']
        f=cash(t)
        ensure(entry==at(r['buy']) and exit==at(r['sell']) and not t.get('isShort') and
               origin['strategyNumber']==link['strategyID']==int(r['number']) and
               origin['strategyRevisionID']==link['revision'] and t['ticker']==r['ticker'] and
               link['entryDecisionId']==t['entryDecision']['id'] and all(f[k]==D(r[k]) for k in f),'link')
        ensure(not cases or at(cases[-1]['closed'])<entry,'overlapping positions')
        paid,sold=[D(str(flow[k])).quantize(D('.0000001')) for k in ('EntryNotionalRub','ExitNotionalRub')]
        ensure(abs((paid+sold)*D('.0005')-f['fees'])<D('.000001'),'fee model')
        name=t['ticker']
        cases.append(dict(index=n,number=int(r['number']),ticker=name,decision=r['decision'],opened=entry.isoformat(),
                          closed=exit.isoformat(),scope=r['scope'],ordinal=int(r['numberInDay']),exit=r['exitKind'],
                          tick=TICK[name],qty=t['qty'],paid=paid,sold=sold,**f))
    ensure(sum(r['net'] for r in cases)==D(prior['active']['all']['net']),'net')
    return dict(checked=CUT.isoformat(),environment='SANDBOX',source=prior['source'],
                qaExcluded=len(qa),openAtCut=0,marketValue=prior['marketValue'],
                executionAuthorized=False,validatedOOS=False,cases=cases)


if __name__=='__main__':
    data=snapshot(Path(sys.argv[1]))
    bars=[minutes(r['ticker'],at(r['opened']),at(r['closed'])) for r in data['cases']]
    write(DATA/'trades.json',data)
    write(DATA/'minutes.json',bars)
    print(len(data['cases']),sum(map(len,bars)))
