"""Relate order-record timing to the first observed drawdown, without publishing IDs."""
from datetime import datetime as DT,timedelta
from decimal import Decimal as D
from pathlib import Path
from runpy import run_path
import json
import sys

HERE=Path(__file__).resolve().parent
EV=HERE.parents[2]/'docs/ui-audit/evidence'
at=DT.fromisoformat
US=timedelta(microseconds=1)
M=timedelta(minutes=1)


def check_live(frozen,rows):
    # The existing reader verifies the whole order prefix, matches buy and
    # sale allocations by decision and checks the native decision chain.
    r=run_path(str(HERE.parent/'protection_fills/proof.py'))
    h,_,pairs=r['fetch'](frozen)
    paths=r['collect'](pairs)
    for i,(p,case,row) in enumerate(zip(pairs,frozen['cases'],rows,strict=True)):
        actual=r['result'](p['trade'],case,{side:paths[i,side] for side in (True,False)})
        assert actual==row
        for order in p['rows']:
            assert order['recordedDeltas']==1 and order['feeConfirmed'] and order['filledShares']==order['requestedShares']==case['qty']
    assert r['header'](r['get']('orders')['recordedHistory'])==r['header'](h)
    assert r['source']()==r['SOURCE']


def analyze(live):
    def data(name):
        return json.loads((EV/name).read_bytes())
    frozen=data('proactive-week-2026-12-20/trades.json')
    minutes=data('proactive-week-2026-12-20/minutes.json')
    fills=data('protection-fills-2026-12-20/fills.json')
    opportunity=data('protection-opportunity-2026-12-20/opportunities.json')
    assert frozen['environment']==fills['environment']=='SANDBOX' and frozen['source']==fills['source']
    assert not any(v[k] for v in (frozen,fills,opportunity) for k in ('executionAuthorized','validatedOOS'))
    assert len(fills['rows'])==fills['exactCashPairs']==20 and fills['weeklyOrders']-fills['excludedTestOrders']==40
    if live:
        check_live(frozen,fills['rows'])
    result=[]
    for i,(entry,tape,row,reference) in enumerate(zip(frozen['cases'],minutes,fills['rows'],opportunity['positions'],strict=True),1):
        assert entry['index']==reference['index']==row['index']==i
        for key in ('ticker','qty'):
            assert entry[key]==row[key]==reference[key]
        assert str(entry['number'])==str(row['number'])==str(reference['strategy'])
        assert D(entry['net'])==D(reference['actual'])==D(row['net'])
        assert D(entry['sold'])-D(entry['paid'])-D(row['fees'])==D(entry['net'])
        for side,key in (('buy','opened'),('sale','closed')):
            stamp=row[side]
            assert at(stamp['candidate'])<=at(stamp['attempt'])<=at(stamp['fill'])==at(entry[key])==at(reference[key])
        opened,closed=at(entry['opened']),at(entry['closed'])
        assert closed<=at(row['sale']['returned'])
        delay=(opened-at(row['buy']['returned']))//US
        assert delay!=0 and tape
        first=None
        for end,high,close,volume in tape:
            tm=at(end)
            assert opened<=tm-M<tm<=closed and volume>0
            if first is None and D(close)*entry['qty']<=D(entry['paid'])*D('0.995'):
                first=tm
        assert (first.isoformat() if first else None)==reference['firstDrop']
        result.append(dict(index=i,ticker=row['ticker'],strategy=row['number'],net=row['net'],fees=row['fees'],
                           exit=row['kind'],category=reference['category'],afterReplyUS=delay,
                           toFirstDropUS=(first-opened)//US if first else None))
    groups={}
    for name,late in [('after',True),('byResponse',False)]:
        subset=[x for x in result if (x['afterReplyUS']>0)==late]
        losses=[x for x in subset if D(x['net'])<0]
        groups[name]=dict(count=len(subset),losses=len(losses),net=str(sum(D(x['net']) for x in subset)),
                          negative=str(sum(D(x['net']) for x in losses)),fees=str(sum(D(x['fees']) for x in subset)),
                          stops=sum(x['exit']=='stop' for x in subset),
                          excludingStops=str(sum(D(x['net']) for x in subset if x['exit']!='stop')))
    return dict(through=fills['through'],groups=groups,positions=result,executionAuthorized=False,validatedOOS=False)


if __name__=='__main__':
    assert sys.argv[1:] in ([],['--live'])
    print(json.dumps(analyze(bool(sys.argv[1:])),indent=2,ensure_ascii=False))
