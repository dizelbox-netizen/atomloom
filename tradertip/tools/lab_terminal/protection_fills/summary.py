"""Regenerate the aggregate numbers and table from the public results alone."""
import csv
from pathlib import Path
import sys
import json
sys.path.insert(0,str(Path(__file__).resolve().parent))
from proof import DOC, SOURCE, CUT, D, ensure, at, audit, write

def delta(b,a):
    return round((at(b)-at(a)).total_seconds()*1000000)

def assemble(dest):
    data=json.loads((DOC/'fills.json').read_bytes())
    cases=audit.read('trades.json')['cases']
    rows=data['rows']
    ensure(data['source']==SOURCE and data['environment']=='SANDBOX' and at(data['through'])==CUT
           and not any(data[k] for k in ('installed','executionAuthorized','validatedOOS'))
           and len(set(data['negativeTests']))==len(data['negativeTests'])==52
           and data['exactCashPairs']==len(rows)==len(cases)==20
           and data['weeklyOrders']-data['excludedTestOrders']==2*len(rows), 'incomplete review')
    table=[]
    for r,c in zip(rows,cases,strict=True):
        ensure(all(r[k]==c[k] for k in ('index','ticker','number','qty','net','fees')) and c['exit']==r['kind']
               and D(r['price'])*r['qty']==D(c['sold']) and D(c['gross'])-D(r['fees'])==D(r['net'])
               and D(c['sold'])-D(c['paid'])==D(c['gross']), 'weekly figures')
        record={k:r[k] for k in ('index','ticker','number','qty','kind')}
        for side,key in (('buy','opened'),('sale','closed')):
            t=r[side]
            ensure(at(t['candidate'])<=at(t['attempt'])<=at(t['returned'])
                   and at(t['attempt'])<=at(t['fill'])==at(c[key]),'action time')
            record.update({side+'_'+k:t[k] for k in ('candidate','attempt','returned','fill')})
            record[side+'_attempt_to_record_us']=delta(t['fill'],t['attempt'])
            record[side+'_response_to_record_us']=delta(t['fill'],t['returned'])
        if r['kind']=='stop':
            trigger=D(c['paid'])*D('.98')
            ensure(D(r['threshold'])==D(c['paid'])-trigger and D(r['beyondAtQuote'])==trigger-D(r['bid'])*r['qty']>=0
                   and D(r['afterQuote'])==D(r['bid'])*r['qty']-D(c['sold'])
                   and at(c['opened'])<at(r['quote'])<=at(r['sale']['candidate']),'stop check')
        if r['kind']=='profitLock':
            ensure(D(c['sold'])-D(r['limit'])*r['qty']==D(r['aboveLimit'])>=0,'limit')
        record.update({k:r.get(k,'') for k in ('price','net','fees','limit','aboveLimit','quote','bid',
                                               'threshold','beyondAtQuote','afterQuote')})
        table.append(record)
    sums={}
    for kind in ('all','profitLock','formula','stop'):
        group=[t for t in table if kind=='all' or t['kind']==kind]
        delays=sorted(t['sale_attempt_to_record_us'] for t in group)
        sums[kind]=dict(count=len(group),positive=sum(D(t['net'])>0 for t in group),
                        buyRecordedAfterReturn=sum(t['buy_response_to_record_us']>0 for t in group),
                        saleRecordedAfterReturn=sum(t['sale_response_to_record_us']>0 for t in group),
                        saleAttemptToRecordUS=[delays[0],delays[-1]])
        for name in ('net','fees','aboveLimit','threshold','beyondAtQuote','afterQuote'):
            if group[0][name]!='':
                sums[kind][name]=str(sum(D(t[name]) for t in group))
    ensure(sums['profitLock']['count']==5 and sums['formula']['count']==13 and sums['stop']['count']==2
           and sums['all']['positive']==8 and sums['all']['buyRecordedAfterReturn']==5
           and sums['all']['saleRecordedAfterReturn']==0, 'unexpected summary')
    write(dest/'summary.json',sums)
    with (dest/'fills.csv').open('x',encoding='utf-8-sig',newline='') as f:
        w=csv.DictWriter(f,fieldnames=list(table[0]),delimiter=';')
        w.writeheader()
        w.writerows(table)

if __name__=='__main__':
    assemble(Path(sys.argv[1]))
