"""Read-only Sandbox check, including reconciliation with no visible holdings."""
from pathlib import Path
import json
import math
import sys
from http.client import HTTPException

sys.path.insert(0,str(Path(__file__).resolve().parent.parent/'protection_trace'))
from status import ensure, get, snapshot

ALARMS={
    'ORDER_OUTCOME_UNCERTAIN':'Неизвестен результат заявки.',
    'ORDER_HISTORY_RECONCILIATION':'История заявок требует сверки с брокером.',
    'ACCOUNTING_RECONCILIATION':'Не совпали данные учёта. Нужна сверка с брокером.',
    'WORKING_ORDER_SYNC_PENDING':'Движок ждёт сверки рабочих заявок.',
    'FILL_JOURNAL_BLOCKED':'Журнал исполнений заблокирован.',
    'CLOSED_TRADE_PUBLICATION_PENDING':'Закрытая сделка ждёт записи в историю.',
}
NOTICES={
    'journal':'Не подтверждена полная запись решений.',
    'history':'Нужно проверить журнал исполнений.',
    'truncated':'Список ограничений неполный.',
    'unknown_version':'Версия программы отличается от проверенной r807.',
    'disabled':'Проактивная защита отключена или недоступна.',
    'engine_off':'Автоторговля выключена.',
    'manual':'Включён ручной режим. Проверьте ожидающие подтверждения.',
    'waiting':'Есть заявки, ожидающие подтверждения.',
    'unconfirmed':'Нет прямого подтверждения проверки всех текущих позиций.',
    'unpriced':'Последний цикл не подтвердил цену спроса для всех наблюдений.',
    'budget':'В открытом торговом окне действует ограничение дневного бюджета новых входов.',
}
BOOLEAN=('formulaTiming','proactive','profitLockAvailable','manual')


def settings(d):
    ensure(d['environment']=='SANDBOX' and all(type(d[x]) is bool for x in BOOLEAN),'settings')
    p=d['trading']['protection']
    ensure(all(type(p[k]) is bool for k in ('lockEnabled','rebuyEnabled')) and
           all(type(p[k]) in (float,int) and math.isfinite(p[k]) for k in ('priceBand','sessionPriceBand')),
           'protection settings')
    enabled=(p['lockEnabled'] and p['rebuyEnabled'] and p['rescueMode']=='adaptive' and
             p['priceBand']>0 and p['sessionPriceBand']>0)
    ensure(d['proactive']==(d['profitLockAvailable'] and enabled),'switch differs')
    return tuple(d[x] for x in BOOLEAN)+(p,)


def restrictions(d):
    rows=d['restrictions']
    ensure(d['schema']=='local-execution-status-v1' and d['environment']=='SANDBOX' and
           d['engineAvailable'] is True and d['executionAuthorized'] is False and d['readOnly'] is True and
           type(d['manual']) is bool and type(d['truncated']) is bool and type(d['totalRestrictions']) is int and
           d['totalRestrictions']>=len(rows) and d['truncated']==(d['totalRestrictions']>len(rows)),
           'status')
    return (d['manual'],d['totalRestrictions'],d['truncated'],sorted((x['scope'],x['code']) for x in rows))


def inspect(fetch=get):
    # Read settings and restrictions on each side of the positions/orders
    # snapshot. Do not forward order history or transport text into the result.
    limits=[]
    config=[]
    def read(key):
        d=fetch(key)
        if key=='execution/status':
            limits.append(restrictions(d))
            config.append(settings(fetch('settings')))
        if key=='orders':
            info.append(d)
        return d
    info=[]
    s=snapshot(read)
    orders,=info
    ensure(len(limits)==len(config)==2 and limits[0]==limits[1] and config[0]==config[1],'changed settings')
    formula,proactive,available,manual,_=config[0]
    ensure(manual is limits[0][0] is orders['manual'] and formula is orders.get('labFormulaTrading',False)
           and type(s['tradeOn']) is type(s['marketOpen']) is bool,'inconsistent engine')
    codes={code for _,code in limits[0][3]}
    history=orders.get('recordedHistory') or {}
    audit=orders.get('decisionAudit') or {}
    pending=len(orders['pending'] or [])
    flags=[]
    def warn(condition,name):
        if condition: flags.append(name)
    warn(not s['r807'],'unknown_version')
    warn(limits[0][2],'truncated')
    warn(history.get('recoveryBlocked') is not False or history.get('readOnly') is not True or
         history.get('status')!='ready' or history.get('beyondCheckpointBytes')!=0 or
         history.get('legacyRecords')!=0 or history.get('issue'),'history')
    warn(audit.get('state')!='recording' or audit.get('missedCycles')!=0 or audit.get('incompleteSegments',0)!=0,'journal')
    warn(not (formula and available and proactive),'disabled')
    warn(not s['tradeOn'],'engine_off')
    warn(manual,'manual')
    warn(pending,'waiting')
    warn(s['openPositions'] and s['observation'] not in ('recorded','running'),'unconfirmed')
    warn(s['openPositions'] and s['cycle']['state']=='recorded' and s['cycle']['priced']<s['cycle']['observed'],'unpriced')
    warn(s['marketOpen'] and 'PROACTIVE_BUDGET_BLOCKED' in codes and
         'SESSION_SCHEDULE_CLOSED' not in codes,'budget')
    alerts=sorted(codes.intersection(ALARMS))
    state=('reconcile' if alerts else 'review' if flags else 'working_orders' if s['workingOrders']
           else 'no_exposure' if not s['openPositions'] else 'running' if s['observation']=='running' else 'recorded')
    return dict(checked=s['checked'],environment='SANDBOX',port=18080,r807=s['r807'],
                tradeOn=s['tradeOn'],marketOpen=s['marketOpen'],manual=manual,
                protectionConfigured=proactive and formula,workingOrders=s['workingOrders'],
                openPositions=s['openPositions'],pending=pending,state=state,alerts=alerts,notices=flags,
                lastCycle=s['cycle']['state'],entryBudgetBlocked='PROACTIVE_BUDGET_BLOCKED' in codes,
                coveragePercent=None,executionAuthorized=False)


def message(result):
    lines=['TraderTip · SANDBOX · 127.0.0.1:18080',
           'Проактивная защита включена в настройках.' if result['protectionConfigured'] else
           'Включение проактивной защиты не подтверждено.',
           'Торговое окно открыто.' if result['marketOpen'] else 'Торговое окно закрыто.',
           f"Позиций {result['openPositions']}, рабочих заявок {result['workingOrders']}, ждут подтверждения {result['pending']}."]
    lines.extend(ALARMS[x] for x in result['alerts'])
    lines.extend(NOTICES[x] for x in result['notices'])
    if result['entryBudgetBlocked'] and 'budget' not in result['notices']:
        lines.append('Для новых входов действует ограничение дневного бюджета.')
    summary={
        'no_exposure':'Сейчас нет открытых позиций для проверки.',
        'working_orders':'Есть рабочие заявки. Их исполнение ещё не подтверждено этим снимком.',
        'running':'Цикл ещё выполняется.',
        'recorded':'Счётчики последнего цикла согласованы с числом позиций.',
        'reconcile':'До сверки не повторяйте заявку по этому снимку.',
    }
    if result['state'] in summary:
        lines.append(summary[result['state']])
    lines.append('По одному снимку нельзя определить долю проверенных минут.')
    return '\n'.join(lines)


def main(args,fetch=get):
    if args not in ([],['--json']):
        print('Использование: monitor.py [--json]',file=sys.stderr)
        return 2
    try:
        result=inspect(fetch)
    except (OSError,HTTPException,ValueError,TypeError,KeyError,IndexError,AttributeError,OverflowError):
        print('Не удалось получить согласованный снимок песочницы на 18080. Проверка не подтверждена.',file=sys.stderr)
        return 2
    print(json.dumps(result,ensure_ascii=False,sort_keys=True,indent=2) if args else message(result))
    return int(bool(result['alerts'] or result['notices']))


if __name__=='__main__':
    sys.exit(main(sys.argv[1:]))
