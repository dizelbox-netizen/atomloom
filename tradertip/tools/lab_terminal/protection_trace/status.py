"""Safe point-in-time summary for r807 or the proposed journal extension. Local GETs only."""
from datetime import datetime
from pathlib import Path
import json
import sys

sys.path.insert(0,str(Path(__file__).resolve().parents[3]))
from tools.lab_terminal.decision_audit.audit import get, at, MSK, ensure
from tools.lab_terminal.storage.stage import SOURCE

RETRY = {'internal','deadline','unavailable','stale'}
FAILURES = RETRY | {'access','order_status','cancellation','cancelled','throttled','interrupted','unconfirmed'}


def span(start, stop):
    delta = at(stop)-at(start)
    ensure(delta.total_seconds() >= 0, 'Время этапов расходится')
    return round(delta.total_seconds()*1000,3)


def timings(raw, retried):
    ensure(raw['Version']==1,'Неизвестный формат времени')
    result = dict(waitMS=span(raw['Requested'],raw['Admitted']),quotesMS=None,accountMS=None,retryMS=None)
    q,account,retry=(raw.get(k) for k in ('Quotes','Account','Retry'))
    ensure(bool(retry)==retried,'Не подтверждён повтор запроса')
    if q:
        span(raw['Admitted'],q['Started'])
        result['quotesMS']=span(q['Started'],q['Finished'])
        ensure(type(q['Skipped']) is bool and (not q['Skipped'] or result['quotesMS']==0),'Время котировок')
        result['quotesSkipped']=q['Skipped']
    if account:
        ensure(q,'Нет данных об этапе котировок')
        span(q['Finished'],account['Started'])
        result['accountMS']=span(account['Started'],account['Finished'])
    if retry:
        ensure(account and q['Skipped'] and retry['Reason'] in RETRY,'Неизвестная причина повтора')
        span(account['Started'],retry['Started'])
        result['retryMS']=span(retry['Started'],retry['Finished'])
        span(retry['Finished'],account['Finished'])
        result['retryReason']=retry['Reason']
    return result


def describe(cycle):
    """Report the cycle, never infer coverage or actual fills from its counters."""
    result=dict(state='no_record',timing=None,coveragePercent=None)
    if cycle.get('state')=='running':
        return dict(result,state='running')
    if cycle.get('state')=='waiting' and cycle.get('stage')=='closed_market':
        return dict(result,state='closed_market')
    guard=cycle.get('labGuard')
    if not guard or 'traceStored' not in guard or not guard.get('timing'):
        return result
    keys=('traceStored','decisionCaptured','recorded','accountRetried')
    ensure(all(type(guard[k]) is bool for k in keys),'Неизвестный статус записи')
    stored,captured,recorded,retried=(guard[k] for k in keys)
    counts={k:guard[k] for k in ('observed','priced','minutes','candidates')}
    ensure(all(type(v) is int and v>=0 for v in counts.values()) and
           counts['minutes']<=counts['priced']<=counts['observed'] and counts['candidates']<=counts['priced'],
           'Счётчики проверки расходятся')
    result.update(counts,decisionCaptured=captured,traceStored=stored,recorded=recorded,
                  timing=timings(guard['timing'],retried))
    ensure(not recorded or stored,'Нет подтверждения записи')
    if guard.get('gap'):
        gap=guard['gap']
        ensure(not captured and counts['observed']==0 and gap['Reason'] in FAILURES and
               gap['AccountRetried'] is retried,'Неоднозначная причина пропуска')
        return dict(result,state='gap' if recorded else 'unstored_gap',reason=gap['Reason'])
    ensure(counts['observed']>0 and (not recorded or captured) and result['timing']['accountMS'] is not None,
           'Противоречивый статус проверки')
    if not stored:
        state='not_written'
    elif not captured:
        state='partial_decision'
    elif not recorded:
        state='unconfirmed'
    else:
        state='recorded'
    return dict(result,state=state)


def snapshot(fetch=get):
    def holdings(view):
        # The Go map order, elapsed holding time and last market prices can
        # change without a fill. Match the identity and size of each holding.
        positions=view['positions']
        result={p['ticker']:(p['entryTime'],p['qty'],p['owner'],p['avgPrice']) for p in positions}
        ensure(len(result)==len(positions),'Повтор позиции')
        return result

    def status():
        s=fetch('execution/status')
        ensure(s['readOnly'] and not s['executionAuthorized'] and s['engineAvailable']
               and s['environment']=='SANDBOX','Нужна штатная песочница')
        return s['sourceSHA256']
    version=status()
    first=fetch('agent/positions')
    orders=fetch('orders')
    second=fetch('agent/positions')
    ensure(status()==version and holdings(first)==holdings(second) and first['orders']==second['orders'],
           'За время чтения изменилось состояние счёта')
    n=len(second['positions'])
    last=describe(orders['cycle'])
    if not n:
        observation='no_exposure'
    elif not orders['tradeOn']:
        observation='engine_off'
    elif last['state'] in ('closed_market','no_record'):
        observation='check_not_confirmed'
    elif any(p['owner']!='engine' or p['qty']<=0 for p in second['positions']):
        observation='unmatched_position'
    elif last['timing'] and any(at(p['entryTime'])>=at(orders['cycle']['startedAt']).replace(microsecond=0)
                                for p in second['positions']):
        observation='unmatched_position'
    elif last['state']=='recorded' and last['observed']!=n:
        observation='count_changed'
    else:
        observation=last['state']
    return dict(checked=datetime.now(MSK).isoformat(),environment='SANDBOX',r807=version==SOURCE,
                marketOpen=orders['marketOpen'],tradeOn=orders['tradeOn'],openPositions=n,
                workingOrders=len(second['orders']),observation=observation,cycle=last,
                executionAuthorized=False)


if __name__=='__main__':
    if sys.argv[1:] not in ([],['--json']):
        raise SystemExit('Использование: status.py [--json]')
    s=snapshot()
    if sys.argv[1:]:
        print(json.dumps(s,ensure_ascii=False,indent=2,sort_keys=True))
    else:
        print(f"SANDBOX · порт 18080 · позиций {s['openPositions']} · заявок {s['workingOrders']}")
        print('Автоторговля включена.' if s['tradeOn'] else 'Автоторговля выключена.',
              'Рынок открыт.' if s['marketOpen'] else 'Торговая сессия закрыта.')
        print({
            'no_exposure':'Сейчас сопровождать нечего. Процент проверок не определён.',
            'engine_off':'Есть позиция при выключенной автоторговле.',
            'check_not_confirmed':'Есть позиция без прямого подтверждения проверки.',
            'unmatched_position':'Последний цикл нельзя однозначно связать с текущими позициями.',
            'count_changed':'Число позиций и число наблюдений расходятся.',
            'running':'Цикл ещё выполняется.',
            'partial_decision':'Проверка записана, полной записи решения нет.',
            'gap':'Проверка прервалась. Причина записана.',
            'unstored_gap':'Проверка прервалась, запись причины не подтверждена.',
            'not_written':'Запись проверки не подтверждена.',
            'unconfirmed':'Состояние журнала требует сверки.',
            'recorded':'Результат цикла записан. Счётчики относятся только к этому циклу.',
        }[s['observation']])
        if s['openPositions'] and s['cycle']['timing']:
            c=s['cycle']
            print(f"Наблюдений {c['observed']}, принятых цен спроса {c['priced']}, проверенных минут {c['minutes']}, сигналов {c['candidates']}.")
            if 'reason' in c:
                print('Причина пропуска',c['reason'])
            for key,label in [('waitMS','Ожидание доступа к циклу'),('quotesMS','Котировки'),
                              ('accountMS','Основная сверка счёта'),('retryMS','Из неё повторное чтение')]:
                if c['timing'][key] is not None:
                    print(f"{label} — {c['timing'][key]} мс")
