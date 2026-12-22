"""Export disjoint counts of candidate windows. Nothing is labelled as an observed quote."""
import csv
from datetime import timedelta
from decimal import Decimal as D
import io
import json
from pathlib import Path
import sys

HERE=Path(__file__).resolve().parent
sys.path.insert(0,str(HERE.parent/'proactive_week'))
from weekly_capture import DATA, at, ensure
DOC=DATA.parent/'protection-opportunity-2026-12-20'
PREV=DATA.parent/'protection-controls-2026-12-20'
LABELS=['Вход','Бумага','Стратегия','Покупка МСК','Закрытие МСК','Кто закрыл','Результат с комиссиями ₽',
        'Полных M1','Возможных окон','С авторежимом','Только ручной режим','Без профиля','Ошибка записи решения',
        'Без окна','Самый длинный перерыв в торговых минутах подряд','Начало перерыва МСК','Первый сигнал модели МСК']
EXITS=dict(formula='Формула',stop='Аварийный стоп',profitLock='Фиксация прибыли')


def rows(folder):
    read=lambda path:json.loads(path.read_bytes())
    previous=read(PREV/'week.json')
    study=read(folder/'study.json')
    replay=read(folder/'replay.json')
    controls=read(PREV/'impact.json')
    cases=read(DATA/'trades.json')['cases']
    series=read(DATA/'minutes.json')
    clocks=read(DATA.parent/'protection-coverage-2026-12-20/intervals.json')['rows']
    addition=read(DOC/'addition.json')
    series[-1].extend(addition['extra'])
    clocks[-1]=addition['clock']
    model=replay['models']['last']['extended']['signals']
    output=[]
    fmt=lambda t:t.strftime('%d.%m.%Y %H:%M:%S')
    for t,bars,clock,w,c,s in zip(cases,series,clocks,previous['windows'],previous['cases'],model,strict=True):
        i=t['index']
        ensure(i==clock['index']==c['index']==w['index'] and t['ticker']==c['ticker'] and
               t['ticker'] in ('MAGN','VKCO','OZON','LKOH') and t['number']==c['number'] and t['net']==c['net'],'cohort')
        base=set(clock['overlap'])
        manual={x['bar'] for x in w['otherMinutes'] if x['modes']==['manual']}
        unknown={x['bar'] for x in w['otherMinutes'] if x['modes']==['unavailable']}
        auto=base-manual-unknown
        error={x['bar'] for x in study['extra'] if x['index']==i and x['stage']=='capture_error'}
        possible=base|error
        absent=set(range(len(bars)))-possible
        ensure(len(base)==w['possible'] and len(auto)==w['auto'] and
               len(bars)==sum(map(len,(auto,manual,unknown,error,absent))) and not base&error,'not disjoint')
        # Adjacent available bars separated by a break in trading cannot extend one outage.
        run=longest=0
        start=last=None
        for j in sorted(absent):
            t0=at(bars[j][0])
            run=run+1 if last and t0-last==timedelta(minutes=1) else 1
            if run>longest:
                longest,start=run,t0-timedelta(minutes=run-1)
            last=t0
        ensure(s==controls['models']['last']['full']['signals'][i-1],'new signal')
        if s:
            ensure(any(at(bars[j][0])==at(s['at']) for j in auto),'signal not in automatic window')
        output.append([i,t['ticker'],int(t['number']),fmt(at(t['opened'])),fmt(at(t['closed'])),EXITS[t['exit']],
                       str(D(t['net']).normalize()).replace('.',','),len(bars),len(possible),len(auto),len(manual),
                       len(unknown),len(error),len(absent),longest,fmt(start) if start else '',fmt(at(s['at'])) if s else ''])
    ensure(len(output)==20 and [sum(r[j] for r in output) for j in range(7,14)]==[3931,3683,3629,1,51,2,248],'totals')
    return output


def export(folder):
    stream=io.StringIO(newline='')
    out=csv.writer(stream,delimiter=';',lineterminator='\n')
    out.writerow(LABELS)
    out.writerows(rows(folder))
    return stream.getvalue().encode('utf-8-sig')


if __name__=='__main__':
    folder=Path(sys.argv[1])
    content=export(folder)
    with (folder/'coverage.csv').open('xb') as stream:
        stream.write(content)
