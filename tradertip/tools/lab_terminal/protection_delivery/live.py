"""Bounded, read-only observations. No session data or broker identifiers in output."""
from pathlib import Path
from runpy import run_path
from datetime import datetime
import json
import time
import sys

HERE=Path(__file__).resolve().parent
base=run_path(str(HERE.parent/'protection_rebind/open_snapshot.py'))
get,rv,ensure,at,MSK,number=(base[k] for k in ('get','rv','ensure','at','MSK','number'))
STATES=base['RECOVERY']|{'loss_limit','confirm_loss','bid_check'}


def sample(read=get,clock=lambda:datetime.now(MSK)):
    status=rv['check_status'](read('execution/status'))
    first=read('agent/positions')
    orders=read('orders')
    view=read('portfolio?poll=1')
    second=read('agent/positions')
    base['same'](first,second)
    now=clock()
    _,positions=base['observations'](first,view,orders,now)
    received=at(view['retrievedAt'])
    ensure(orders['manual']==status['manual'] and status==rv['check_status'](read('execution/status')),'unstable')
    for p in positions:
        if 'checkedAt' not in p:
            continue
        obj=view['positionReferences'][p['ticker']]['protection']['profitLock']
        for k in ('arm','minimumNet','retreatTicks'):
            if number(obj.get(k)):
                p[k]=obj[k]
        p['adaptive']=obj.get('recoveryMode')=='adaptive'
        p['triggered']=obj.get('recoveryTriggered',False) is True
        p.pop('recovery',None)
        p.pop('minute',None)
        policy=obj.get('recoveryPolicy') or {}
        dec=obj.get('recovery') or {}
        if not p['adaptive'] or not dec.get('minute') or dec.get('state') not in STATES:
            continue
        t=at(dec['minute'])
        checked=at(p['checkedAt'])
        if t!=checked.replace(second=0,microsecond=0) or (t-at(p['opened'])).total_seconds()<60:
            continue
        ensure(type(policy['wait']) is int and 3<=policy['wait']<=240 and number(policy['loss']) and
               .001<=policy['loss']<=.1 and all(number(dec[k]) for k in ('low','top','retreat','net','worst'))
               and 0<dec['low']<=dec['top'] and dec['retreat']>0,'invalid observation')
        p['recovery']=dict(minute=t.isoformat(),wait=policy['wait'],loss=policy['loss'],
                           **{k:dec[k] for k in ('state','low','top','retreat','net','worst')})
    return dict(retrieved=received.isoformat(),positions=positions,working=len(first['orders']),
                pending=len(orders['pending'] or []),marketOpen=orders['marketOpen'],manual=orders['manual'],
                tradeOn=orders['tradeOn'],coveragePercent=None,executionAuthorized=False,environment='SANDBOX',port=18080)


def collect(n,interval):
    ensure(1<=n<=60 and 15<=interval<=90,'bounded sample')
    for i in range(n):
        if i:
            time.sleep(interval)
        try:
            d=sample()
        except (ValueError,TypeError,KeyError,OSError,AttributeError,IndexError,OverflowError):
            d=dict(unconfirmed=datetime.now(MSK).isoformat())
        print(json.dumps(d,sort_keys=True,allow_nan=False),flush=True)
        if d.get('positions')==[]:
            return


if __name__=='__main__':
    collect(*map(int,sys.argv[1:])) if sys.argv[1:] else collect(1,15)
