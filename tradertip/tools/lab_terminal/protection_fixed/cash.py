"""Reconstruct account cash without the per-trade net amounts, then split gains and losses."""
import csv,gzip,hashlib,io,json,sys
from pathlib import Path
from datetime import datetime,timedelta,timezone
from decimal import Decimal as D
from collections import defaultdict

MSK=timezone(timedelta(hours=3))


def raw(path,expected):
    body=gzip.decompress(path.read_bytes())
    if hashlib.sha256(body).hexdigest()!=expected:
        raise ValueError('changed data '+path.name)
    return json.loads(body)


def scenario(row):
    return row['period'],int(row['delay']),row['cost']


def verify(folder):
    if not __debug__:
        raise ValueError('assertions required')
    replay=Path(__file__).resolve().parents[3]/'docs/ui-audit/evidence/protection-match-2026-12-21/replay.json.gz'
    purchases=raw(replay,'4f8b2ceefcc258b5a01fbcc58853bc9475e87e5616d73f07efa63c179330d5c7')
    observed=raw(folder/'observations.json.gz','994f5dab295d87c3a1000fd59c7bbf2a49c679a141fe6677b75fcce5471a7f0c')
    original={scenario(r):r for r in purchases['runs'] if r['mode']=='baseline'}
    data={scenario(r):r for r in observed['runs']}
    groups=defaultdict(list)
    with gzip.open(folder/'positions.csv.gz','rt') as f:
        for row in csv.DictReader(f):
            groups[scenario(row),row['mode']].append(row)
    with (folder/'effects.csv').open() as f:
        totals=list(csv.DictReader(f))
    expected={(k,m) for k in original for m in ('weak','persistent')}
    assert len(totals)==len(expected)==16 and set(groups)==expected and original.keys()==data.keys()
    report=[]
    for line in totals:
        k,m=scenario(line),line['mode']
        expected.remove((k,m))
        run=original[k]
        fee=D('.0005') if k[-1]=='base' else D('.001')
        values=[]
        balance=[]
        for fill in run['fills']:
            turnover=D(fill['Price'])*fill['Shares']
            if fill['Entry']:
                balance.append(-turnover-D(fill['CommissionRub']))
            else:
                balance[-1]+=turnover-D(fill['CommissionRub'])
        for r,flow,p in zip(groups[k,m],balance,data[k]['positions'],strict=True):
            assert int(datetime.fromisoformat(r['opened']).timestamp())==p['Opened']
            assert int(r['shares'])==p['Shares'] and r['ticker']==p['Ticker'] and int(r['strategy'])==p['Owner']
            if int(r['remaining']):
                flow+=D(p['Mark'])*int(r['remaining'])*(1-fee)
            accruals=p['Accruals'] or []
            before=flow+sum(D(a['Rub']) for a in accruals)
            after=before
            for order in p[m.capitalize()]['Attempts'] or []:
                if order['State']=='filled':
                    assert int(r['filled'])==1
                    cutoff=str(datetime.fromtimestamp(order['Resolved'],MSK).date())
                    bought=D(p['Price'])*p['Shares']
                    received=D(order['Price'])*p['Shares']
                    after=received-bought-fee*(received+bought)+sum(D(a['Rub']) for a in accruals if a['Day']<=cutoff)
            assert before==D(r['originalNet']) and after==D(r['afterNet']) and after-before==D(r['difference'])
            values.append((before,after))
        start,end=zip(*values)
        assert sum(start)==D(run['total'])==D(line['originalRub'])
        assert sum(end)==D(line['fixedRub'])
        losing=lambda xs: -sum(min(x,0) for x in xs)
        winning=lambda xs: sum(max(x,0) for x in xs)
        saving=losing(start)-losing(end)
        foregone=winning(start)-winning(end)
        assert saving-foregone==D(line['fixedChangeRub'])
        report.append(dict(mode=m,period=k[0],delay=k[1],cost=k[2],originalLossRub=losing(start),
            afterLossRub=losing(end),reducedLossRub=saving,originalProfitRub=winning(start),
            afterProfitRub=winning(end),foregoneProfitRub=foregone,changeRub=saving-foregone,
            originalNegative=sum(x<0 for x in start),afterNegative=sum(x<0 for x in end),
            improvedLosingTrades=sum(x<0 and x<y for x,y in values),deeperLosses=sum(y<x<0 for x,y in values),
            originalWorst=min(start),afterWorst=min(end)))
    out=io.StringIO()
    writer=csv.DictWriter(out,fieldnames=report[0].keys(),lineterminator='\n')
    writer.writeheader()
    writer.writerows(report)
    return out.getvalue().encode()


if __name__=='__main__':
    folder=Path(sys.argv[1])
    result=verify(folder)
    target=folder/'cash.csv'
    if sys.argv[2:]==['--save']:
        with target.open('xb') as f:
            f.write(result)
    elif sys.argv[2:] or target.read_bytes()!=result:
        raise ValueError('different account cash')
    print('Сверены денежные потоки и изменения прибыли и убытков по 16 сравнениям.')
