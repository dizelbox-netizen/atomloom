"""Generate the local, standalone portfolio review from checked simulation receipts."""
import argparse
import csv
from decimal import Decimal as D
from functools import lru_cache
from pathlib import Path

from catalog import CARDS
from search import ROOT, DIVIDENDS
from entry_selection import COSTS, groups, early_screen
from entry_study import (HOME,PERIODS,SAFE,approved,pairs,arm,read,checked,file_digest,save,sha,pack,load_roster,
                         verify,orders,ledger,reference,GATES,settings,audit,summarize)


def require(ok):
    if not ok:
        raise ValueError('inconsistent portfolio evidence')


def trade_statistics(values):
    """Realized money, one observation per flat-to-flat trade, including scratch trades."""
    pnl=[D(x) for x in values]
    require(all(x.is_finite() for x in pnl))
    wins=[x for x in pnl if x>0]
    losses=[x for x in pnl if x<0]
    streak=longest=0
    for x in pnl:
        streak=streak+1 if x<0 else 0
        longest=max(streak,longest)
    def mean(items):
        return float(sum(items,D(0))/len(items)) if items else None
    return dict(meanNet=mean(pnl),meanWin=mean(wins),meanLoss=mean(losses),losingStreak=longest,
                profitFactor=float(sum(wins,D(0))/-sum(losses)) if losses else None,
                winRate=100*len(wins)/len(pnl) if pnl else None)


@lru_cache(maxsize=2)
def dividend_calendar(pin):
    path=ROOT/'data/archive/lab-minute-panel/terms/dividends'/(pin+'.json')
    archive=checked(path,pin)
    require(pin==DIVIDENDS and archive['schema']=='tradertip-verified-dividend-events-v1')
    return tuple((e['exDay'],e['ticker'],D(e['amountRub'])) for e in archive['events'])


def dividends_by_trade(fills,events,start,end):
    """Accrue on the quantity carried into the ex-date, ahead of any same-day fills."""
    events=iter(sorted(e for e in events if start<=e[0]<=end))
    pending=next(events,None)
    shares=0
    ticker=None
    totals=[]
    def accrue(before):
        nonlocal pending
        while pending and (before is None or pending[0]<=before):
            if shares and pending[1]==ticker:
                totals[-1]+=pending[2]*shares
            pending=next(events,None)
    for f in fills or []:
        accrue(f['SourceMinute'][:10])
        if f['Entry']:
            require(not shares)
            totals.append(D(0))
            shares=f['Shares']
            ticker=f['Ticker']
        else:
            require(ticker==f['Ticker'] and shares>=f['Shares'])
            shares-=f['Shares']
    accrue(None)
    return totals


def closing_costs(fills):
    """Price drift from the unadjusted minute open, plus fees on all child fills."""
    costs = []
    left=0
    for f in fills or []:
        size=f['Shares']
        require(type(size) is int and size>0 and f['Entry']==f['Buy'])
        if f['Entry']:
            require(left==0)
            left=size
            cost,exits=D(0),D(0)
            original=size
        else:
            left-=size
            require(left>=0)
            exits+=D(f['Price'])*size
        shift=(D(f['Price'])-D(str(f['CandleOpen'])))*(1 if f['Buy'] else -1)
        cost+=shift*size+D(f['CommissionRub'])
        if left==0:
            costs.append((cost,exits/original))
    return costs


def row(run,selection,scenario):
    gate=selection.get('studyGate','')
    allowed=set(pairs(selection))
    rec=arm(run,scenario)
    matches=orders(run,gate,allowed,scenario)
    book=ledger(rec,allowed,scenario=scenario)
    f=rec['Formula']
    costs=closing_costs(rec['Fills'])
    dividends=dividends_by_trade(rec['Fills'],dividend_calendar(DIVIDENDS),run['From'],run['Through'])
    require(len(dividends)==f['Entries'])
    income=sum(dividends,D(0))
    marked=D(f['NetRub'])-D(f['ClosedNetRub'])-income
    require(book['residual'] or marked==0)
    require(len(costs)==f['Closed']==len(book['trades']))
    require(sum((c for c,_ in costs),D(0))==D(f['ClosedExecutionCostRub']))
    require(D(f['ClosedGrossRub'])-D(f['ClosedExecutionCostRub'])==D(book['closedRub']))
    items=[]
    for i,trade in enumerate(book['trades']+([book['residual']] if book['residual'] else [])):
        event=matches[i]
        require((trade['number'],trade['ticker'])==(event['Number'],event['Ticker']))
        v=event['Votes']
        opened='closed' not in trade
        items.append([trade['number'],trade['ticker'],event['At'][:16],trade['entered'][:16],
                      trade.get('closed','')[:16],trade['shares'],float(trade['entryPrice']),
                      None if opened else float(costs[i][1]),None if opened else float(costs[i][0]),
                      None if opened else float(trade['netRub']),v['Count'],v['BestCount'],v['SeveralIntervals'],
                      event['EligibleTickers'],trade['partialExits'],float(dividends[i])])
    counts=run['EntryBudgetCounts'][scenario]['formula']
    attempts=(counts['Study'] or {}).get('Orders') or []
    return dict(start=run['From'],end=run['Through'],sessions=run['Sessions'],closed=f['Closed'],
                unavailable=f['Checks']['unavailable'],evaluated=f['Checks']['evaluated'],
                unclosed=float(D(f['NetRub'])-D(f['ClosedNetRub'])),
                dividends=float(income),marked=float(marked),
                gross=float(f['ClosedGrossRub']),fees=float(f['ClosedExecutionCostRub']),
                fixed=float(f['ClosedNetRub']),net=float(f['NetRub']),without=float(f['WithoutBestFiveRub']),
                attempts=len(attempts),tiedAttempts=sum(a['Votes']['BestCount']>1 for a in attempts),
                multipleAttempts=sum(a['Votes']['Count']>1 for a in attempts),
                framesAttempts=sum(a['Votes']['SeveralIntervals'] for a in attempts),
                stockAttempts=sum(a['EligibleTickers']>1 for a in attempts),
                tied=sum(q[11]>1 for q in items),multi=sum(q[10]>1 for q in items),
                frames=sum(q[12] for q in items),stocks=sum(q[13]>1 for q in items),
                entries=len(items),wins=book['winners'],losses=book['losers'],checks=f['Checks'],trades=items,
                **trade_statistics(t['netRub'] for t in book['trades']))


def collect(dest):
    setup=approved()
    roster=load_roster(dest/'snapshot.json')
    ref,controls=reference(roster,setup['config'])
    report=read(dest/'results.json')
    spec=checked(dest/'protocol.json',report['protocol'])
    require(spec['setup']==setup and spec['roster']==roster['sha256'] and spec['gates']==list(GATES))
    require(spec['baseline']==sha(pack(controls)) and spec['release']==roster['release']==spec['build']['release'])
    engines,_,_=settings(setup['config'])
    control_engine=file_digest(engines/'expanded')
    folder=HOME/'entry-study'/report['protocol']
    exclusions=read(dest/'exclusions.json')
    screen=checked(dest/'early-screen.json',exclusions['screen'])
    require(screen['scope']==report['protocol'] and all(r[k] is False for k in SAFE for r in (spec,report,screen,exclusions)))
    data,originals={},{}
    def control_for(root,selection,period):
        control=read(root/'control'/(sha(pack(selection))+'.'+period+'.json'))
        require(control['engineSHA256']==control_engine and control['sha256']==sha(pack(control['data'])))
        audit(control['data'],selection,period)
        return control['data']
    def add(label,expected,period,pin,base,root=folder):
        k=sha(pack(expected))
        require(checked(root/(k+'.selection.json'),k)==expected)
        rec=read(root/(k+'.'+period+'.json'))
        require(rec['engine']==spec['build']['program'] and sha(pack(rec['data']))==rec['digest']==pin)
        verify(rec['data'],expected,period,base,reference_run=originals[period] if expected.get('studyGate') else None)
        if label=='original':
            originals[period]=rec['data']
        for r in rec['data']['Runs']:
            for cost in COSTS:
                key='/'.join([label,period,cost,str(r['Delay'])])
                result=dict(row(r,expected,cost),active=pairs(expected))
                require(key not in data or data[key]==result)
                data[key]=result
        return rec['data']
    for gate in GATES:
        label=gate or 'original'
        expected=dict(ref,studyGate=gate) if gate else ref
        out=report['results'][label]
        require(sha(pack(expected))==out['selection'])
        for p,pin in zip(PERIODS,out['receipts']):
            rec=add(label,expected,p,pin,controls[p])
            if label=='original' and p=='early':
                require(sha(pack(rec))==screen['early'] and pack(early_screen(ref,rec))==pack(screen['screen']))
            for r in rec['Runs']:
                for cost in COSTS:
                    stored=(out['base'] if cost=='base' else out)['metrics'][p+str(r['Delay'])]
                    require(all(arm(r,cost)['Formula'][field]==stored[field] for field in ('NetRub','ClosedNetRub','Closed','Entries')))
    for label,sel in groups(ref,screen['screen']).items():
        k=sha(pack(sel))
        require(k==screen['selections'][label])
        out=exclusions['results'][label]
        rec=add(label,sel,'late',out['receipt'],control_for(folder,sel,'late'))
        for v in out['rows']:
            m=data['/'.join([label,'late',v['cost'],str(v['delay'])])]
            require(m['net']==float(v['net']) and m['closed']==v['closed'])
    titles={}
    for rule in ref['strategies']:
        card=checked(CARDS/(rule['idea']+'.json'),rule['cardSHA256'])
        titles[str(rule['number'])]=card['title']
    require(len(data)==8*len(GATES)+4*len(exclusions['results']))
    # Pin the names in the template to this roster. A different screen needs
    # new captions, even if the number of profitable pairs did not change.
    require(screen['screen']['profits']==[[61,'OZON']] and
            screen['screen']['losses']==[[135,'MAGN'],[157,'OZON'],[1986,'LKOH']])
    impulse=read(dest/'impulse.json')
    plan=checked(dest/'impulse-plan.json',impulse['plan'])
    require(plan['reference']==report['protocol'] and plan['excluded']==['T']
            and all(r[k] is False for k in SAFE for r in (plan,impulse)))
    require(set(plan['selections'])==set(impulse['results'])==
            {kind+'_'+group for kind in ('parent','first','breakout') for group in ('OZON','SMLT','universe')})
    root=folder/'impulse'/impulse['plan']
    for name,selection in plan['selections'].items():
        record=impulse['results'][name]
        label='positive' if name=='parent_OZON' else name
        if label=='positive':
            require(record['receipts'][1]==exclusions['results']['positive']['receipt'])
        history=[add(label,selection,p,pin,control_for(root,selection,p),root)
                 for p,pin in zip(PERIODS,record['receipts'])]
        for cost in COSTS:
            arms=[dict(Runs=[arm(r,cost) for r in rec['Runs']]) for rec in history]
            require(record[cost]==summarize(arms,joint=True))
    titles.update({'991600061':'Вариант №61 · первое превышение 2%',
                   '991600062':'Вариант №61 · новый максимум'})
    require(approved()==setup and len(data)==128)
    return dict(tag=spec['build']['tag'],asOf=roster['asOf'],titles=titles,runs=data,receipt=report['protocol'],**SAFE)


def publish(dest):
    data=collect(dest)
    keys=['start','end','sessions','attempts','multi','frames','stocks','entries','closed','wins','losses',
          'gross','fees','fixed','unclosed','net','without','evaluated','unavailable',
          'meanNet','meanWin','meanLoss','losingStreak','profitFactor','winRate','dividends','marked']
    with (dest/'scenarios.csv').open('w',encoding='utf-8-sig') as f:
        writer=csv.writer(f,delimiter=';')
        writer.writerow(['Вариант','Период','Расходы','Задержка, мин','С','По','Сессий','Попыток','Входы с несколькими сигналами',
                         'Несколько интервалов','Выбор из нескольких акций','Входы','Закрытия','Выигрыши','Убытки','Валовой итог, ₽',
                         'Издержки закрытий, ₽','Чистый итог закрытий, ₽','Разница с итогом счёта, ₽',
                         'С остатком, ₽','Без 5 лучших дней, ₽','Формул оценено','Оценок недоступно',
                         'Средний результат сделки, ₽','Средний выигрыш, ₽','Средний убыток, ₽',
                         'Наибольшая серия убытков','Фактор прибыли','Прибыльных сделок, %',
                         'Начислено дивидендов, ₽','Вклад незакрытой позиции без дивидендов, ₽'])
        for label,m in data['runs'].items():
            writer.writerow(label.split('/')+['' if m[k] is None else str(m[k]).replace('.',',') for k in keys])
    with (dest/'impulse.csv').open('w',encoding='utf-8-sig') as f:
        writer=csv.writer(f,delimiter=';')
        writer.writerow(['Формула','Акции','Период','Издержки','Задержка, мин','Закрытия','Чистый итог, ₽',
                         'С остатком, ₽','Без 5 лучших дней, ₽','Максимальная просадка, %'])
        for label,result in read(dest/'impulse.json')['results'].items():
            rule,group=label.split('_')
            for cost in COSTS:
                for key,m in result[cost]['metrics'].items():
                    writer.writerow([rule,group,key[:-1],cost,key[-1]]+[str(m[k]).replace('.',',') for k in
                                    ('Closed','ClosedNetRub','NetRub','WithoutBestFiveRub','MaxDrawdownPct')])
    compact={label:{k:v for k,v in m.items() if k not in ('trades','active')} for label,m in data['runs'].items()}
    save(dest/'verified.json',dict(scope=data['receipt'],runs=compact,**SAFE))
    render_html(data,dest/'index.html')
    print(len(compact),'scenarios',sum(r['closed'] for r in compact.values()),'closes',file_digest(dest/'index.html'))


def render_html(data,path):
    template=Path(__file__).with_name('entry_report.html').read_text()
    require(template.count('__STUDY_JSON__')==1)
    text=template.replace('__STUDY_JSON__',pack(data).decode().replace('<',r'\u003c'))
    path.write_text(text)


if __name__=='__main__':
    parser=argparse.ArgumentParser()
    parser.add_argument('dest',type=Path)
    publish(parser.parse_args().dest)
