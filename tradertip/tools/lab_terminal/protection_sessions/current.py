"""Snapshot of receipt eligibility. Never infer that the engine actually evaluated a candle."""
from pathlib import Path
from datetime import datetime
from hashlib import sha256
from datetime import timedelta
import json,re,sys
sys.path.insert(0,str(Path(__file__).resolve().parent))
from schedule import ARCHIVE,ns,load,ensure,at,MINUTE
from review import current,check_status,get,MSK


def received(now):
    prefix=now.strftime('%Y/%m/%d')
    receipts=[]
    for f in (ARCHIVE/'receipts'/prefix).glob('[a-f0-9]*.json'):
        ensure(re.fullmatch('[a-f0-9]{64}',f.stem),'receipt path')
        r,_=load(f,f.stem)
        if ns(r['ReceivedAt'])<=ns(now):
            receipts.append(r)
    receipts.sort(key=lambda x:ns(x['ReceivedAt']))
    if not receipts:return None
    ensure(all(ns(a['ReceivedAt'])<ns(b['ReceivedAt']) and ns(a['ObservedAt'])<ns(b['ObservedAt'])
        for a,b in zip(receipts,receipts[1:])),'receipt rollback or conflicting clock')
    r=receipts[-1]
    pin=r['PublicationSHA256']
    ensure(re.fullmatch('[a-f0-9]{64}',pin),'invalid publication pin')
    doc=load(ARCHIVE/'publications'/prefix/(pin+'.json'),pin)[0]
    ensure(doc['Schema']=='tqbr-runtime-schedule-v1' and doc['Calendar']['Board']=='TQBR' and
           ns(doc['ObservedAt'])==ns(r['ObservedAt'])<=ns(r['ReceivedAt'])<ns(doc['ValidUntil']),'invalid receipt')
    by_symbol={}
    sources=set()
    for row in doc['Calendar']['Records']:
        symbol=row.get('Ticker','')
        ensure(ns(row['PublishedAt'])<=ns(row['KnownAt'])<=ns(r['ObservedAt']),'late record')
        ensure(row['Day']==str(now.date()) and symbol not in by_symbol,'unexpected version')
        source=row['SourceSHA256']
        ensure(re.fullmatch('[a-f0-9]{64}',source),'unverified source')
        if source not in sources:
            source_file=ARCHIVE/'sources'/(source+'.source')
            ensure(source_file.resolve()==source_file and sha256(source_file.read_bytes()).hexdigest()==source,'source changed')
            sources.add(source)
        by_symbol[symbol]=row['Phases'] or []
    ensure('' in by_symbol,'no board record')
    return dict(received=r['ReceivedAt'],observed=r['ObservedAt'],expires=doc['ValidUntil'],symbols=by_symbol)


def phase_state(p,version,now):
    end=now.replace(second=0,microsecond=0)
    if p['begin']>end-timedelta(minutes=1):return 'first_full_candle_pending'
    if not version or ns(version['received'])>ns(now):return 'no_receipt'
    if ns(version['expires'])<=ns(now):return 'expired'
    if p['ticker'] not in version['symbols']:return 'missing_symbol'
    for key in ('',p['ticker']):
        if not any(r['Mode']=='CONTINUOUS' and ns(r['From'])<=ns(end)-MINUTE and ns(now)<ns(r['Until'])
                   for r in version['symbols'][key]):
            return 'outside_phase'
    return 'possible_by_receipt'


def snapshot():
    status=check_status(get('execution/status'))
    start=get('agent/positions')
    portfolio=get('portfolio?poll=1')
    second=get('agent/positions')
    now=datetime.now(MSK)
    held=current(portfolio,start,now)
    ensure(current(portfolio,second,now)==held and start['orders']==second['orders'],'position changed')
    version=received(now)
    results=[dict(ticker=p['ticker'],state=phase_state(p,version,now)) for p in held]
    timing=None
    if version:
        timing={k:version[k] for k in ('received','observed','expires')}
        timing.update(delaySeconds=(ns(version['received'])-ns(version['observed']))/10**9,
                      expired=ns(version['expires'])<=ns(now))
    ensure(check_status(get('execution/status'))==status,'market status changed')
    return dict(checked=now.isoformat(),workingOrders=len(second['orders']),runtime=status,
        instrumentStates=results,latestReceiptToday=timing,openPositions=len(held),
        calendarReview=[x['ticker'] for x in results if x['state'] in ('expired','missing_symbol','outside_phase','no_receipt')],
        evaluatedMinutes=None,executionAuthorized=False,environment='SANDBOX')


if __name__=='__main__':
    print(json.dumps(snapshot(),indent=2))
