"""Publish the daily and minute results side by side without changing the running UI."""
from pathlib import Path
import argparse
import csv
from daily_shock import (KIND, SAFE, EVIDENCE, require, file_digest, read, checked, save)
from daily_shock_history import load
from daily_shock_verify import inspect_runs
from entry_report import render_html

DROP='От открытия цена упала на 1,5% или больше. Падение достигло как минимум полутора средних дневных диапазонов за 20 предыдущих сессий.'
RECOVERY=DROP+' К закрытию цена вернула хотя бы половину падения.'
RULES={
    'fixed':('Снижение на 2%', 'Цена опускалась на 2% или больше от открытия.'),
    'scaled':('Необычное снижение', DROP),
    'recovery':('Выкуп', RECOVERY),
    'volume':('Выкуп с объёмом', RECOVERY+' Объём достиг 1,5 среднего за те же 20 сессий или превысил его.')}
ORDERS={'alphabetical':('По алфавиту','При равенстве сигналов выбираем первую акцию по алфавиту.'),
        'reverse':('Обратный порядок','При равенстве сигналов выбираем последнюю акцию по алфавиту.'),
        'order':('По результату 2017–2021','Выбор при равенстве сигналов определяют результаты на истории 2017–2021 годов.'),
        'picks':('Прошли отбор','В обеих частях 2017–2021 годов по десять или больше закрытий с суммарным плюсом. Прошла только MOEX.')}


def write_table(dest,header,rows):
    with dest.open('w',encoding='utf-8-sig',newline='') as file:
        w=csv.writer(file,delimiter=';')
        w.writerow(header)
        for r in rows:
            require(len(r)==len(header))
            w.writerow([str(round(v,6)).replace('.',',') if isinstance(v,float) else v for v in r])


def publish(dest):
    audit=read(dest/'audit.json')
    spec=checked(dest/'plan.json',audit['plan'])
    ranked=checked(dest/'rank-plan.json',audit['rank'])
    require(ranked['parent']==audit['plan'] and not audit['mismatches'] and
            spec['design']==file_digest(dest/'PROTOCOL.md') and ranked['selectionDesign']==file_digest(dest/'RANKING.md'))
    original=read(dest/'minutes.json')
    later=read(dest/'rank-results.json')
    history=load(spec,'2026-11-30')
    a,examples,records=inspect_runs(original,spec,history)
    b,_,more=inspect_runs(later,ranked,history)
    require(a==audit['totals'] and b==audit['ranked'] and audit['examples']==examples)
    require(not (set(records)&set(more)))
    records.update(more)
    daily=read(dest/'daily.json')
    require(daily['plan']==audit['plan'] and all(v[k] is False for v in
            (daily,original,later,spec,ranked,audit) for k in SAFE))
    snap=read(EVIDENCE/'active-selection-2026-12-16/snapshot.json')
    require(snap['sha256']==spec['config']['roster'] and spec['build']['release']==snap['release'])
    require({k:d['picks'] for k,d in ranked['rank'].items() if d['picks']}=={'scaled':['MOEX']})
    names={**spec['selections'],**ranked['selections']}
    groups=[]
    options,titles,labels={},{},{}
    for kind in ('volume','recovery','scaled','fixed'):
        title,desc=RULES[kind]
        keys=[]
        for mode,(order,detail) in ORDERS.items():
            key=kind+'-'+mode
            if key not in names:
                continue
            number=str(names[key]['strategies'][0]['number'])
            titles[number]=title
            labels[number]='D1 · '+str(KIND.index(kind)+1)
            options[key]=[title+' · '+order,desc+' '+detail]
            keys.append(key)
        groups.append([title,keys])
    rows=[]
    for key,m in records.items():
        name,period,cost,lag=key.split('/')
        if name in spec['selections']:
            past=[(dates,daily['results'][name+'/'+w+'/'+cost]) for w,dates in
                  [('first','2017–2021'),('second','2022–2025')]]
        else:
            past=[('2022–2025',later['daily'][name+'/'+cost])]
        m['past']=[(dates,run['net'],run['staleMarks'],len(run['flagged'])) for dates,run in past]
        rows.append([options[name][0],m['start'],m['end'],lag,'обычные' if cost=='base' else 'двойные',
                     m['attempts'],m['entries'],m['closed'],m['wins'],m['gross'],m['fees'],m['fixed'],
                     m['dividends'],m['marked'],m['net'],m['without'],m['control'],m['net']-m['control'],
                     m['unavailable'],m['net']-m['dividends'],key])
    write_table(dest/'minutes.csv',['Правило и выбор акции','С','По','Задержка, мин','Расходы','Попыток','Входов',
        'Закрытий','В плюс','Валовой, ₽','Расходы, ₽','Чистый по закрытиям, ₽','Дивиденды, ₽','Остаток без дивидендов, ₽',
        'Итог, ₽','Без пяти лучших дней, ₽','Без условия входа, ₽','Преимущество, ₽','Недоступно оценок','Без начисленных дивидендов, ₽','Сценарий'],rows)
    daily_rows=[]
    for src in (daily['results'],later['daily']):
        for key,m in src.items():
            n=key.split('/')[0]
            daily_rows.append([options[n][0],m['start'],m['end'],'обычные' if key.endswith('/base') else 'двойные',
                             m['sessions'],m['closed'],m['net'],m['without'],m['drawdownPct'],m['staleMarks'],len(m['flagged']),key])
    write_table(dest/'daily.csv',['Правило и выбор акции','С','По','Расходы','Сессий','Закрытий','Итог, ₽',
             'Без пяти лучших дней, ₽','Просадка, %','Нет свежей цены','Разрывы при удержании','Сценарий'],daily_rows)
    require(len(records)==104 and len(daily_rows)==42)
    stats=dict(total=len(records),positive=sum(m['net']>0 for m in records.values()),
               positiveWithoutDividends=sum(m['net']>m['dividends'] for m in records.values()),
               withoutBest=sum(m['without']>0 for m in records.values()),
               ahead=sum(m['net']>m['control'] for m in records.values()),
               qualified=[k for k,r in records.items() if r['without']>0 and r['closed']>=10 and
                          r['fixed']>0 and r['net']>r['control'] and not r['unavailable']],
               profitableDaily=sum(r[6]>0 for r in daily_rows),
               methods=[k for k in names if all(x['fixed']>0 and x['net']>x['control'] and x['without']>0
                   and x['closed']>=10 and not x['unavailable'] and all(p[1]>0 and not any(p[2:]) for p in x['past'])
                   for key,x in records.items() if key.split('/')[0]==k)])
    intro=('Из '+str(stats['total'])+' сценариев прибыль дали '+str(stats['positive'])+
           ', без начисленных дивидендов — '+str(stats['positiveWithoutDividends'])+
           '. После вычитания пяти лучших дней в плюсе осталось '+str(stats['withoutBest'])+
           '. Ни одно правило не прошло все проверки. В 10:05 МСК берём последнюю закрытую дневную свечу. '
           'Для покупки нужно закрытие ниже открытия. Сигнал на выход при прибыли или убытке от 2,5% либо после третьей сессии.')
    render_html(dict(headline='Покупка после резкого снижения',intro=intro,groups=groups,variants=options,
                labels=labels,titles=titles,runs=records,asOf=snap['asOf'],tag=spec['build']['tag'],**SAFE),
                dest/'index.html')
    save(dest/'summary.json',dict(stats,**SAFE))
    print(stats)


if __name__=='__main__':
    p=argparse.ArgumentParser()
    p.add_argument('dest',type=Path)
    publish(p.parse_args().dest)
