"""Closed-position attribution by strategy number without changing price rules."""
import csv
from decimal import Decimal as D
import json
from pathlib import Path
import sys

ROOT=Path(__file__).resolve().parents[3]
WEEK=ROOT/'docs/ui-audit/evidence/proactive-week-2026-12-20'
CYCLE=ROOT/'docs/ui-audit/evidence/protection-cycle-2026-12-20'


def table():
    trades=json.loads((WEEK/'trades.json').read_bytes())['cases']
    tests=json.loads((CYCLE/'replay.json').read_bytes())['rows']
    rows=[]
    for t,x in zip(trades,tests,strict=True):
        if (t['index'],t['ticker'],t['number'])!=(x['index'],x['ticker'],x['strategy']) or x['all']!=x['matched']:
            raise ValueError('Different weekly inputs')
        net=D(t['net'])
        if net!=D(t['sold'])-D(t['paid'])-D(t['fees']):
            raise ValueError('Invalid cash reconciliation')
        rows.append((t['number'],net,t['exit']=='profitLock',bool(x['all'])))
    report=[]
    for number in sorted({r[0] for r in rows}):
        items=[r for r in rows if r[0]==number]
        losses=[n for _,n,_,_ in items if n<0]
        absent=[n for _,n,_,signal in items if n<0 and not signal]
        locks=[n for _,n,exit_lock,_ in items if exit_lock]
        report.append([number,len(items),len(losses),sum(losses),len(absent),sum(absent),
                       len(locks),sum(locks),sum(r[1] for r in items)])
    sums=[sum(r[j] for r in report) for j in range(1,9)]
    if sums!=[20,12,D('-5518.879625'),10,D('-4868.862575'),5,D('1983.0996'),D('-3087.036175')]:
        raise ValueError('Unexpected week')
    return sorted(report,key=lambda r:r[-1])


if __name__=='__main__':
    with open(sys.argv[1],'x',encoding='utf-8-sig',newline='') as f:
        out=csv.writer(f,delimiter=';')
        out.writerow(['Стратегия','Входы','Убыточные','Сумма убытков, ₽','Без сигнала из убыточных',
                      'Убытки без сигнала, ₽','Фиксации прибыли','Итог фиксаций, ₽','Всего, ₽'])
        out.writerows(table())
