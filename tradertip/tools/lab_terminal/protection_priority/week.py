"""Count real sell intents during each of the twenty settled positions. No identifiers in output."""
from collections import Counter
from decimal import Decimal
from pathlib import Path
import sys
import io
import csv
import json
import runpy

HERE=Path(__file__).resolve().parent
orders=runpy.run_path(str(HERE.parent/'protection_receipts/orders.py'))
ns,ensure,clock=(orders[k] for k in ('ns','ensure','clock'))
EV=orders['SUMMARY'].parent.parent


def observed():
    journals=orders['load']()
    _,submissions,fills=journals
    sales=json.loads(orders['FILLS'].read_bytes())['rows']
    positions=clock['readgz'](orders['SUMMARY'])['positions']
    with (EV/'proactive-week-2026-12-20/weekly.csv').open(encoding='utf-8-sig') as f:
        week=list(csv.DictReader(f,delimiter=';'))
    evidence=[]
    for tr,sale,item in zip(positions,sales,week,strict=True):
        proof=orders['bind'](sale,tr,*journals)
        start,end=ns(sale['buy']['fill']),ns(sale['sale']['fill'])
        ensure(start<end and item['ticker']==sale['ticker'] and item['exitType']==sale['kind'] and
               int(item['index'])==proof['index'] and int(item['strategy'])==sale['number'] and
               Decimal(item['net'])==Decimal(sale['net']),'weekly match')
        def inside(row):
            return row['ticker']==sale['ticker'] and start<=ns(row['at'])<=end
        sent=[x for x in submissions if inside(x) and not x['done'] and not x['request']['isBuy']]
        executed=[x for x in fills if inside(x) and not x['buy']]
        ensure(len(sent)==len(executed)==1 and sent[0]['brokerBound'] and ns(executed[0]['at'])==end and
               executed[0]['shares']==sale['qty'] and ns(sent[0]['at'])>=ns(sale['sale']['attempt']) and
               ns(sent[0]['at'])<=end and sent[0]['request']['shares']==sale['qty'],'unexpected sell path')
        evidence.append(dict(index=proof['index'],day=item['day'],ticker=sale['ticker'],strategy=item['strategy'],
            net=item['net'],exitType=sale['kind'],sellIntents=len(sent),sellFills=len(executed),
            soldShares=sale['qty'],earlierIntents=sum(ns(x['at'])<ns(sale['sale']['attempt']) for x in sent),
            modelSignal=item['modelSignal'],category=item['category']))
    validate(evidence)
    return clock['csv_bytes'](evidence)


def validate(rows):
    losses=[r for r in rows if Decimal(r['net'])<0]
    ensure([int(x['index']) for x in rows]==list(range(1,21)) and
           all(int(x['sellIntents'])==int(x['sellFills'])==1 and int(x['earlierIntents'])==0 and
               int(x['soldShares'])>0 for x in rows),'week order counts')
    ensure(len(losses)==12 and sum(Decimal(x['net']) for x in rows).quantize(Decimal('.01'))==Decimal('-3087.04')
           and Counter(x['exitType'] for x in losses)=={'formula':10,'stop':2}
           and sum(bool(x['modelSignal']) for x in losses)==2
           and Counter(x['category'] for x in losses)=={'noRebound':5,'shallow':4,'limit':1,'earlier':2},
           'week observations')


if __name__=='__main__':
    ensure(sys.argv[1:] in ([],['--saved']),'usage')
    if sys.argv[1:]:
        data=(EV/'protection-priority-2026-12-21/week.csv').read_text(encoding='utf-8')
        validate(list(csv.DictReader(io.StringIO(data))))
    else:
        sys.stdout.buffer.write(observed())
