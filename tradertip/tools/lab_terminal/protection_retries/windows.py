"""Annotate modelled decisions with the original calendar and recorded cycle overlap."""
import csv
import gzip
import io
import sys
from pathlib import Path
from decimal import Decimal as D

EV = Path(__file__).resolve().parents[3]/'docs/ui-audit/evidence'
DOC = EV/'protection-retries-2026-12-21'


def rows():
    with gzip.open(EV/'protection-sessions-2026-12-21/minutes.csv.gz','rt') as file:
        calendar = [r for r in csv.DictReader(file) if int(r['traded'])]
    minutes = {(r['index'],r['end']):r for r in calendar}
    assert len(minutes)==len(calendar)==3931
    with (DOC/'week.csv').open() as file:
        week = [r for r in csv.DictReader(file) if r['method']=='last' and D(r['actual'])<0]
    assert len(week)==24
    groups = {(r['index'],r['delay']):r for r in week if int(r['allAttempts'])}
    assert len(groups)==4
    result = []
    with (EV/'protection-decline-2026-12-20/attempts.csv').open() as file:
        for r in csv.DictReader(file):
            key = r['index'],r['delay']
            if (key not in groups or r['scope']!='full' or r['rule']!='Current'
                    or r['retry']!='True' or r['method']!='last'):
                continue
            hit = minutes[r['index'],r['time']]
            assert groups[key]['ticker']==hit['ticker'] and hit['loss']=='1'
            out = dict(ticker=hit['ticker'],delay=r['delay'],attempt=r['n'],signal=r['time'],
                       limit=r['limit'],state=r['state'],source=r['at'],price=r['price'],volume=r['vol'],
                       eligibleNs=hit['eligibleNs'],eligibleCycle=hit['eligibleCycle'])
            result.append(out)
    for (idx,lag),r in groups.items():
        trials = [x for x in result if x['ticker']==r['ticker'] and x['delay']==lag]
        assert len(trials)==int(r['allAttempts']) and trials[0]['signal']==r['allFirst']
        assert [int(x['attempt']) for x in trials]==list(range(1,len(trials)+1))
        assert [x['signal'] for x in trials if x['state']=='possible']==(
            [r['allFilledSignal']] if r['allFilled']=='1' else [])
    return result


if __name__=='__main__':
    if not __debug__:
        raise ValueError('checking disabled')
    records = rows()
    stream = io.StringIO()
    table = csv.DictWriter(stream,fieldnames=list(records[0]),lineterminator='\n')
    table.writeheader()
    table.writerows(records)
    target = DOC/'windows.csv'
    body = stream.getvalue().encode()
    if sys.argv[1:]==['--save']:
        with target.open('xb') as out:
            out.write(body)
    elif sys.argv[1:] or body!=target.read_bytes():
        raise ValueError('weekly windows differ')
    print('Сверено время модельных попыток по убыточным позициям',len(records))
