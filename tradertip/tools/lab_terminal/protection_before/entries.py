"""Reconcile the 20 decisions, their source observations, order paths and settled cash in memory."""
import csv
from datetime import timedelta
from decimal import Decimal as D
import io
import json
from pathlib import Path
import runpy
import sys

HERE = Path(__file__).resolve().parent
proof = runpy.run_path(str(HERE.parent/'protection_fills/proof.py'))
at, ensure, WEEK = (proof[n] for n in ('at', 'ensure', 'DATA'))
DOC = WEEK.parent/'protection-before-2026-12-21'


def decide(cycle, trade):
    inp = cycle[0]['Envelope']['Input']
    ticker = trade['ticker']
    quotes = [q['Fields'] for q in inp['Quotes'] if q['Fields']['Ticker'] == ticker]
    ensure(len(quotes) == 1, 'ambiguous instrument')
    q = quotes[0]
    d = trade['entryDecision']
    m = d['market']
    begin, observed, now = (at(v) for v in (m['barBegin'], m['observedAt'], d['at']))
    ensure(m['intervalMinutes'] == inp['Config']['StepMins'] == 5 and inp['Config']['TrendBars'] == 20 and
           begin.minute%5 == begin.second == begin.microsecond == 0 and
           begin+timedelta(minutes=5) <= observed <= now < begin+timedelta(minutes=10) and
           m['volumeReceiptID'] and q['EntryMarket'] == m and at(cycle[0]['At']) == now, 'unknown information time')
    ensure(d['ticker'] == ticker and d['buy'] is True and d['referencePrice'] == q['Price'] > 0 and
           type(d['trendOK']) is bool and d['trendOK'] is q['TrendOK'] and
           type(q['TrendDown']) is bool and q['TrendDown'] != q['TrendOK'], 'ambiguous trend')
    ensure(q['BuyLimit'] == cycle[2]['Actions'][0]['Price'] > 0 and
           'вход по формуле Лаборатории' in cycle[2]['Actions'][0]['Reason'], 'unrecognized buy')
    return dict(barEnd=(begin+timedelta(minutes=5)).isoformat(), observed=observed.isoformat(), decision=now.isoformat(),
                stepMinutes=m['intervalMinutes'], trendBars=inp['Config']['TrendBars'],
                price=q['Price'], limit=q['BuyLimit'], trendOK=int(q['TrendOK']), trendDown=int(q['TrendDown']))


def table(items):
    f = io.StringIO(newline='')
    writer = csv.DictWriter(f, fieldnames=list(items[0]), lineterminator='\n')
    writer.writeheader()
    writer.writerows(items)
    return f.getvalue().encode()


def collect():
    frozen = json.loads((WEEK/'trades.json').read_bytes())
    history, trades, pairs = proof['fetch'](frozen)
    cycles = proof['collect'](pairs)
    with (WEEK/'weekly.csv').open(encoding='utf-8-sig') as f:
        details = list(csv.DictReader(f,delimiter=';'))
    with (proof['DOC']/'fills.csv').open(encoding='utf-8-sig') as f:
        fills = list(csv.DictReader(f,delimiter=';'))
    items = []
    for i,(case, pair, row, reference) in enumerate(zip(frozen['cases'], pairs, details, fills, strict=True)):
        t = pair['trade']
        path = cycles[i, True]
        for side in (True,False):
            times = proof['path'](cycles[i,side], t, side)
            ensure(all(at(reference[('buy_' if side else 'sale_')+k])==at(v) for k,v in times.items()), 'order path changed')
        decision = decide(path, t)
        ensure(case['index']==int(row['index'])==int(reference['index'])==i+1 and
               row['ticker']==case['ticker']==reference['ticker'] and D(case['net'])==D(row['net'])==D(reference['net'])
               and case['number']==int(row['strategy']) and at(decision['decision'])<=at(reference['buy_attempt']),
               'weekly reconciliation')
        items.append(dict(index=i+1,ticker=case['ticker'],number=case['number'], **decision,attempt=reference['buy_attempt'],
                          fill=case['opened'],qty=case['qty'],paid=case['paid'],category=row['category'],
                          gross=case['gross'],fees=case['fees'],net=case['net']))
    ensure(len(items)==20 and proof['header'](history)==proof['header'](proof['get']('orders')['recordedHistory']),
           'concurrent change')
    return table(items)


if __name__ == '__main__':
    ensure(sys.argv[1:] in ([], ['--save']), 'usage')
    data = collect()
    path = DOC/'entries.csv'
    if sys.argv[1:]:
        with path.open('xb') as out:
            out.write(data)
    else:
        ensure(path.read_bytes()==data,'entry observations changed')
    print('Сверены котировки, решения, отправки и расчёты для 20 пар покупок и продаж.')
