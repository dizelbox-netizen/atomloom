"""Measure publication-to-receipt time and check instrument source rows."""
from pathlib import Path
from collections import Counter
import sys
sys.path.insert(0,str(Path(__file__).resolve().parent))
from analyze import table,DOC,ensure,at,load
from schedule import ARCHIVE,DAYS,SCHEDULE,TICKERS,ns,verified

HOLDS={'outside_active_main_session','outside_active_evening_session','outside_active_weekend_session',
       'morning_awaiting_instrument_confirmation','weekend_awaiting_instrument_confirmation'}


def timeline():
    data=[]
    publishers={}
    names=load(DOC/'receipts.json')[0]
    for d in DAYS:
        versions=verified(d,names[d],publishers)
        prefix=d.replace('-','/')
        files={load(p)[1]:p for p in SCHEDULE.glob(d.replace('-','')+'-*/current.json')}
        for v in versions:
            source_time=''
            code='confirmed'
            pin=v['key']
            doc=load(ARCHIVE/'publications'/prefix/(pin+'.json'),pin)[0]
            result,digest=load(files[pin].parent/'result.json')
            selected=[r for r in doc['Calendar']['Records'] if r.get('Ticker') in TICKERS]
            if v['boardOnly']:
                states={result['held'][symbol] for symbol in TICKERS}
                ensure(len(states)==1 and states<=HOLDS and result['declared']==0 and not selected,'board-only reason')
                code,=states
            else:
                ensure(len(selected)==len(TICKERS) and v['symbols']==set(TICKERS),'unexpected selection')
                source,={r['SourceSHA256'] for r in selected}
                body=load(ARCHIVE/'sources'/(source+'.source'),source)[0]['marketdata']
                ensure(body['columns']==['SECID','BOARDID','TRADINGSTATUS','TRADINGSESSION','SYSTIME'],'source schema')
                rows=[r for r in body['data'] if r[1]=='TQBR' and r[0] in TICKERS]
                ensure(len(rows)==len(TICKERS) and {r[0] for r in rows}==set(TICKERS) and
                       all(r[2]=='T' and r[4][:10]==d for r in rows),'unconfirmed instrument')
                source_time=min(r[4] for r in rows)
            phase=doc['Calendar']['Records'][0]['Phases'][0]
            ensure((ns(phase['From']),ns(phase['Until']))==v['board'],'phase mismatch')
            data.append(dict(day=d,phaseFrom=phase['From'][11:16],phaseUntil=phase['Until'][11:16],
                sourceClock=source_time,observed=doc['ObservedAt'],receivedNs=v['received'],delayNs=v['received']-v['seen'],
                validUntil=doc['ValidUntil'],reason=code,publication=pin,result=digest))
    return data


if __name__=='__main__':
    data=timeline()
    target=DOC/'timeline.csv'
    raw=table(data)
    if sys.argv[1:]==['--save']:
        with target.open('xb') as out:out.write(raw)
    else:
        ensure(not sys.argv[1:] and raw==target.read_bytes(),'different timing data')
    print(Counter(r['reason'] for r in data),sum(r['delayNs']>=60*10**9 for r in data))
