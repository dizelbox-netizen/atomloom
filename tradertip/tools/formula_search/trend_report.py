"""Reconcile every scenario, compare with both controls and export without broker data."""
import argparse
from collections import Counter
from pathlib import Path

from daily_shock import EVIDENCE, SAFE, checked, file_digest, read, require, save, sha, pack
from daily_shock_report import write_table
from daily_shock_history import load
from daily_shock_verify import inspect_runs
from entry_report import render_html
from trend_pullback import KINDS, ORDERS, signal

TITLE={'trend':'Тренд','dip':'Откат','quiet':'Откат с низким объёмом','turn':'Восстановление','breakout':'Пробой'}
HINT={'trend':'Дополнительных условий нет.',
      'dip':'Два закрытия подряд снижаются.',
      'quiet':'Два закрытия подряд снижаются. Последний объём ниже среднего за прошлые 20 сессий.',
      'turn':'Вчера закрытие снизилось, сегодня оно выше вчерашнего максимума.',
      'breakout':'Закрытие выше максимума за предыдущие 20 сессий.'}


def labels(spec):
    groups,titles,ids,variants=[],{},{},{}
    for k in KINDS:
        names=[]
        for order in ORDERS:
            base=k+'-'+order
            stock=spec['leaders'][base]['ticker']
            for omit in (False,True):
                name=base+('-omit' if omit else '')
                rule,=spec['selections'][name]['strategies']
                require((stock in rule['modes'])!=omit)
                number=str(rule['number'])
                titles[number]=TITLE[k]
                ids[number]='D1 · '+str(KINDS.index(k)+1)
                label='по алфавиту' if order=='alphabetical' else 'обратный порядок'
                tie='первую' if order=='alphabetical' else 'последнюю'
                suffix=' · без '+stock if omit else ''
                note=(' Исключена '+stock+', лидер по закрытиям за 2017–2021 при двойных расходах.') if omit else ''
                variants[name]=[TITLE[k]+' · '+label+suffix, HINT[k]+' При равенстве сигналов выбираем '+tie+' бумагу по алфавиту.'+note]
                names.append(name)
        groups.append([TITLE[k],names])
    return groups,titles,ids,variants


def daily_ok(row):
    return min(row['closedNet'],row['net'])>0 and row['staleMarks']==0 and not row['flagged']


def rejects(r,trend=None):
    checks={'few':r['closed']<10, 'closed':r['fixed']<=0, 'total':r['net']<=0,
            'concentrated':r['without']<=0, 'control':r['net']<=r['control'],
            'gaps':r['unavailable']!=0 or r['checks']['errors']!=0 or r['evaluated']<=0,
            'trend':trend is not None and r['net']<=trend}
    return [k for k,v in checks.items() if v]


def summarize(history,runs):
    summary={}
    for kind in KINDS:
        old=[v for k,v in history.items() if k.startswith(kind+'-')]
        group={k:v for k,v in runs.items() if k.startswith(kind+'-')}
        require(len(old)==16 and len(group)==32)
        failures=Counter()
        for key,r in group.items():
            mode,period,cost,lag=key.split('/')
            comparator=None
            if kind!='trend' and not mode.endswith('-omit'):
                ref='trend-'+mode.split('-')[1]
                comparator=runs['/'.join([ref,period,cost,lag])]['net']
            r['rejected']=rejects(r,comparator)
            failures.update(r['rejected'])
        values=list(group.values())
        good=sum(not r['rejected'] for r in values)
        summary[kind]=dict(historyPositive=sum(r['net']>0 for r in old),
            historyPassed=sum(daily_ok(r) for r in old),positive=sum(r['net']>0 for r in values),
            grossPositive=sum(r['gross']>0 for r in values),closedPositive=sum(r['fixed']>0 for r in values),
            withoutDividends=sum(r['net']>r['dividends'] for r in values),
            withoutBestFive=sum(r['without']>0 for r in values),
            ahead=sum(r['net']>r['control'] for r in values),passed=good,failures=dict(failures),
            eligible=good==len(values) and all(daily_ok(r) for r in old))
    return summary


def publish(dest):
    audit=read(dest/'audit.json')
    plan=checked(dest/'plan.json',audit['plan'])
    result=read(dest/'minutes.json')
    history=read(dest/'daily.json')
    require(plan['design']==file_digest(dest/'PROTOCOL.md') and not audit['mismatches'])
    require(result['plan']==history['plan']==audit['plan'] and all(
            obj[k] is False for k in SAFE for obj in (audit,plan,history,result)))
    require(len(plan['selections'])==20 and set(result['results'])==set(plan['selections']))
    counts,_,runs=inspect_runs(result,plan,load(plan,'2026-11-30'),predicate=signal)
    require(audit['orders']==counts and len(runs)==160)
    past=history['results']
    groups,titles,ids,variants=labels(plan)
    summary=summarize(past,runs)
    rows=[]
    for key,r in sorted(runs.items()):
        mode,period,cost,lag=key.split('/')
        metric=result['results'][mode]['scores'][cost]['metrics'][period+lag]
        r['drawdownPct']=float(metric['MaxDrawdownPct'])
        r['past']=[]
        for label,years in [('first','2017–2021'),('second','2022–2025')]:
            old=past[mode+'/'+label+'/'+cost]
            r['past'].append([years,old['net'],old['staleMarks'],len(old['flagged'])])
        rows.append([variants[mode][0],r['start'],r['end'],lag,'обычные' if cost=='base' else 'двойные',
                     r['entries'],r['closed'],r['wins'],r['gross'],r['fees'],r['fixed'],r['dividends'],
                     r['marked'],r['net'],r['without'],r['control'],r['drawdownPct'],r['unavailable'],
                     'нет' if r['rejected'] else 'да',key])
    write_table(dest/'minutes.csv',['Правило','С','По','Задержка, мин','Расходы','Входы','Закрыто','В плюс',
            'Валовой, ₽','Расходы, ₽','Чистый по закрытиям, ₽','Дивиденды, ₽','Открытая позиция, ₽','Итог, ₽',
            'Без пяти лучших дней, ₽','Без фильтра, ₽','Просадка, %','Недоступно оценок','Прошёл сценарий','Ключ'],rows)
    write_table(dest/'daily.csv',['Правило','С','По','Расходы','Сессии','Закрыто','Чистый по закрытиям, ₽','Итог, ₽',
            'Без пяти лучших дней, ₽','Просадка, %','Нет свежей оценки','Разрывы на удержании','Ключ'],
            [[variants[key.split('/')[0]][0],r['start'],r['end'],'обычные' if key.endswith('/base') else 'двойные',
              r['sessions'],r['closed'],r['closedNet'],r['net'],r['without'],r['drawdownPct'],r['staleMarks'],
              len(r['flagged']),key] for key,r in sorted(past.items())])
    snap=read(EVIDENCE/'active-selection-2026-12-16/snapshot.json')
    require(snap['sha256']==plan['config']['roster'] and plan['build']['release']==snap['release'])
    passed=[k for k,v in summary.items() if v['eligible']]
    positives=sum(v['positive'] for v in summary.values())
    verdict=f'Правил, прошедших отбор, — {len(passed)} из 5.' if passed else 'Ни одно из пяти правил не прошло отбор.'
    intro=(f'{verdict} Из 160 сценариев 2026 года прибыль дали {positives}. '
           'Для покупки нужно закрытие выше цены 20 сессий назад и выше среднего за 20 предыдущих сессий. '
           'Выход по дневному результату позиции от +2,5% или до −2,5%, либо после третьей сессии. '
           'Данные уже использовались для исследований.')
    render_html(dict(headline='Покупка на откате и на пробое',intro=intro,groups=groups,variants=variants,labels=ids,
                titles=titles,runs=runs,asOf=snap['asOf'],tag=plan['build']['tag'],**SAFE),dest/'index.html')
    save(dest/'summary.json',dict(qualified=passed,methods=summary,**SAFE))
    print('passed',passed,'profitable',positives,flush=True)


if __name__=='__main__':
    parser=argparse.ArgumentParser()
    parser.add_argument('dest',type=Path)
    publish(parser.parse_args().dest.resolve())
