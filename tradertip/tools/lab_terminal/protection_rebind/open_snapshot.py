"""Read r807 portfolio observations separately from the historical coverage estimate."""
from collections import Counter
from datetime import datetime
from decimal import Decimal
from http.client import HTTPException
import json
from math import isclose, isfinite
from pathlib import Path
from runpy import run_path
import sys

HERE=Path(__file__).resolve().parent
rv=run_path(str(HERE.parent/'protection_forward/review.py'))
ensure,at,MSK,FORWARD,get=(rv[k] for k in ('ensure','at','MSK','FORWARD','get'))
LOCK={'waiting','armed','below_floor','triggered','priority','book','session','manual','unavailable','structure','off'}
RECOVERY={'warming','watch','recovering','trailing','profit_exit','rebound_exit','below_floor','unavailable'}


def number(value):
    return type(value) in (int,float) and isfinite(value)


def identity(agent):
    rows={}
    for x in agent['positions']:
        t=x['ticker']
        ensure(t not in rows and number(x['avgPrice']) and x['avgPrice']>0 and type(x['qty']) is int,'position')
        rows[t]=(x['entryTime'],x['qty'],x['owner'],x['avgPrice'])
    return rows


def same(first,last):
    ensure(identity(first)==identity(last) and first['orders']==last['orders'],'holdings changed')


def observations(agent,portfolio,orders,now):
    held=rv['current'](portfolio,agent,now)
    receipt=at(portfolio['retrievedAt'])
    until=at(portfolio['validUntil'])
    ensure(receipt<=now<until,'snapshot time')
    positions={x['ticker']:x for x in portfolio['positions'] or []}
    cycle=orders['cycle']
    completed=cycle.get('state')=='completed'
    result=[]
    for ticker,(opened,qty,_,price) in sorted(identity(agent).items()):
        x=positions[ticker]
        ensure(at(opened)<=receipt and number(x['avgPrice']) and abs(price-x['avgPrice'])<=.01,'entry changed')
        row=dict(ticker=ticker,quantity=qty,entryPrice=price,opened=opened,observation='unconfirmed')
        result.append(row)
        ref=(portfolio.get('positionReferences') or {}).get(ticker) or {}
        protection=ref.get('protection') or {}
        lock=protection.get('profitLock') or {}
        if (not ref.get('reference') or ref.get('issue') or at(ref['validUntil'])!=until or
                protection.get('state') not in ('formula','local_stop') or lock.get('state') not in LOCK):
            continue
        row['state']=lock['state']
        if not lock.get('checkedAt') or type(lock.get('shadow')) is not bool:
            continue
        checked=at(lock['checkedAt'])
        if not at(opened)<checked<=receipt:
            continue
        age=(receipt-checked).total_seconds()
        row.update(checkedAt=checked.isoformat(),ageSeconds=round(age,3),shadow=lock['shadow'],
                   observation='prior_scan',sameCompletedCycle=False)
        if completed and at(cycle['startedAt'])<=checked<=at(cycle['finishedAt'])<=receipt:
            row.update(sameCompletedCycle=True,observation='same_cycle_scan')
        if lock.get('basis') in ('bid','M1') and all(number(lock.get(k)) for k in ('price','current','peakPrice','peak')):
            if (0<lock['price']<=lock['peakPrice'] and
                    isclose(lock['price']/price-1,lock['current'],abs_tol=1e-7) and
                    isclose(lock['peakPrice']/price-1,lock['peak'],abs_tol=1e-7)):
                row.update(price=lock['price'],basis=lock['basis'],peakPrice=lock['peakPrice'])
        recovery=lock.get('recovery') or {}
        if recovery.get('state') in RECOVERY and recovery.get('minute'):
            minute=at(recovery['minute'])
            if at(opened)<minute<=checked and minute.second==minute.microsecond==0:
                row.update(recovery=recovery['state'],minute=minute.isoformat())
    return held,result


def history(held,trades,cut,analyze):
    # Analyze private copies. The original snapshot must remain comparable
    # after analyze adds indices, cycle windows, orders and issue counts.
    book=[]
    for t in trades:
        if at(t['exitTime'])<FORWARD or t['strategy'].startswith('Sandbox QA '):
            continue
        ensure(at(t['exitTime'])<=cut,'changed during capture')
        p=rv['settled'](t)
        ensure(p['begin']>=FORWARD,'prior entry')
        book.append(p)
    closed=len(book)
    total=sum((p['net'] for p in book),Decimal(0))
    for p in held:
        ensure(FORWARD<=p['begin']<=cut,'entry boundary')
        book.append(dict(p,end=cut))
    book.sort(key=lambda p:p['begin'])
    for index,p in enumerate(book,1):
        p['index']=index
        ensure(all(q['ticker']!=p['ticker'] or q['end']<=p['begin'] for q in book[:index-1]),'overlap')
    # The legacy event matcher has one active entry per cycle. Split only
    # simultaneous holdings. Counters then refer to position-cycle pairs.
    groups=[book]
    if any(a['end']>b['begin'] for a,b in zip(book,book[1:])):
        groups=[[p for p in book if p['ticker']==t] for t in sorted({x['ticker'] for x in book})]
    counts=Counter()
    excluded=0
    issues=[]
    for group in groups:
        evidence=analyze(group,FORWARD,cut,False)
        counts.update(evidence['counts'])
        excluded+=evidence['excludedMultiEvent']
        issues.extend(r['issues'] for r in evidence['rows'])
    return dict(closed=closed,realizedAfterFees=str(total),counts=dict(counts),
                excludedMultiEvent=excluded,issues=issues)


def snapshot(fetch=get,clock=lambda:datetime.now(MSK),analyze=rv['analyze']):
    status=rv['check_status'](fetch('execution/status'))
    trades=fetch('analytics/trades')
    rv['check_journal'](trades,fetch('analytics?group=strategy'))
    first=fetch('agent/positions')
    orders=fetch('orders')
    portfolio=fetch('portfolio?poll=1')
    second=fetch('agent/positions')
    now=clock()
    same(first,second)
    held,scans=observations(first,portfolio,orders,now)
    cut=min(now,at(first['time']),at(second['time']),at(portfolio['retrievedAt']))
    ensure(cut>=FORWARD and status['manual']==orders['manual'],'settings or clock')
    result=history(held,trades,cut,analyze)
    last=fetch('agent/positions')
    same(first,last)
    ensure(held==rv['current'](portfolio,last,now) and trades==fetch('analytics/trades') and
           status==rv['check_status'](fetch('execution/status')),'changed during review')
    audit=orders.get('decisionAudit') or {}
    recording=audit.get('state')=='recording' and audit.get('missedCycles')==0 and not audit.get('incompleteSegments',0)
    return dict(environment='SANDBOX',r807=True,port=18080,executionAuthorized=False,coveragePercent=None,
                retrievedAt=at(portfolio['retrievedAt']).isoformat(),historyThrough=cut.isoformat(),runtime=status,
                tradeOn=orders['tradeOn'],marketOpen=orders['marketOpen'],workingOrders=len(first['orders']),
                pending=len(orders['pending'] or []),recording=recording,positions=scans,history=result)


def main(args):
    if args not in ([],['--json']):
        return 2
    try:
        data=snapshot()
    except (OSError,HTTPException,ValueError,KeyError,TypeError,AttributeError,OverflowError,IndexError):
        print('Не удалось сверить снимки, историю сделок и журнал. Оценка не подтверждена.',file=sys.stderr)
        return 2
    if args:
        print(json.dumps(data,indent=2,sort_keys=True,ensure_ascii=False,allow_nan=False))
        return 0
    print('TraderTip · SANDBOX · 18080 ·',data['retrievedAt'][:19].replace('T',' '),'МСК')
    print('Открыто позиций',len(data['positions']),'· рабочих заявок',data['workingOrders'])
    labels={'waiting':'ждём роста до порога','armed':'следим за откатом','below_floor':'ниже порога прибыли',
            'triggered':'есть сигнал продажи','priority':'приоритет другого выхода','book':'ждём стакан',
            'session':'ждём торговую сессию','manual':'ручное подтверждение','unavailable':'нет оценки',
            'structure':'по уровням стратегии','off':'защита отключена','warming':'собираем данные',
            'watch':'наблюдение','recovering':'восстановление','trailing':'отслеживаем откат',
            'profit_exit':'фиксация прибыли','rebound_exit':'выход после отскока'}
    if not data['tradeOn'] or data['runtime']['manual']:
        print('Автоматическая отправка заявок не подтверждена.')
    if not data['recording']:
        print('Полнота журнала решений не подтверждена.')
    for p in data['positions']:
        print(p['ticker'],p['quantity'],'шт. · вход',p['entryPrice'],'₽')
        if p['observation']=='unconfirmed':
            print('  Портфель не подтверждает оценку защиты.')
            continue
        label='Последний завершённый цикл' if p['sameCompletedCycle'] else 'Запись оценки вне последнего завершённого цикла'
        print(' ',label,p['checkedAt'][11:19],'МСК ·',labels[p['state']],'· возраст, с',p['ageSeconds'])
        if p['shadow']:
            print('  Режим наблюдения без отправки заявок.')
        if 'price' in p:
            print('  Спрос' if p['basis']=='bid' else '  Цена M1',p['price'],'₽ · пик',p['peakPrice'],'₽')
        if 'minute' in p:
            print('  Отскок ·',labels[p['recovery']],'· минута',p['minute'][11:19],'МСК')
    print('Доля проверенных минут неизвестна. Оценка в портфеле не подтверждает исполнение заявки.')
    return 0


if __name__=='__main__':
    sys.exit(main(sys.argv[1:]))
