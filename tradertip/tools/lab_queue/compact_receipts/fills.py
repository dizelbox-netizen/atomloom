"""Use signed executions to distinguish return on purchases from return on the whole account."""
from screen import Path,D,REGISTRY,closing,readonly,amount,ensure,read,sha,dump,json,sys,csv,Counter,PROFIT
from chart_storage import chart_bytes
from completed_pairs import reconcile
from functools import lru_cache
from screen import ROOT
import re

@lru_cache(maxsize=32)
def distributions(pin):
    ensure(re.fullmatch('[0-9a-f]{64}',pin),'invalid dividend reference')
    path=ROOT/'data/archive/lab-minute-panel/terms/dividends'/(pin+'.json')
    ensure(not path.is_symlink(),'linked dividend archive')
    raw=path.read_bytes()
    ensure(sha(raw)==pin,'dividend hash')
    doc=json.loads(raw)
    values=Counter()
    for event in doc['events']:values[event['ticker'],event['exDay']]+=amount(event['amountRub'])
    return dict(values)

def separate(days,states,symbol,pin,total):
    held=0;cash=D(0);clean=[]
    events=distributions(pin) if pin else {}
    for d,state in zip(days,states,strict=True):
        paid=amount(state.get('dividendNetRub',0))
        ensure(paid==events.get((symbol,d),0)*held,'income differs from carried quantity '+d)
        cash+=paid
        clean.append(dict(state,netRub=str(amount(state['netRub'])-paid),dividendNetRub='0'))
        held=state['residualShares']
    ensure(amount(total.get('dividendNetRub',0))==cash,'income total')
    return clean,cash
from decimal import ROUND_HALF_UP

def signed_fills(db,x):
    data=read(db,'''SELECT r.receipt,r.sha256,c.chart,c.sha256,s.document,s.sha256
      FROM factory_minute_screen r JOIN trial t ON r.trial=t.id AND t.result_sha256=r.sha256
      JOIN specification s ON s.id=t.specification JOIN factory_minute_chart c ON c.trial=r.trial AND c.result_sha256=r.sha256
      WHERE r.trial=? AND length(c.chart) BETWEEN 1 AND 8388608 AND length(s.document) BETWEEN 1 AND 4194304
         AND length(r.receipt) BETWEEN 1 AND 8388608''',(x['trial'],))
    ensure(data is not None,'chart missing')
    rec,pin,raw,sig,doc,h=data
    ensure(sha(rec)==pin==x['pin'] and sha(doc)==h,'ledger hashes')
    r=json.loads(rec);s=json.loads(doc)
    p=s['policy']['execution']
    ensure(r['protocolSHA256']==h and r['trialID']==x['trial'] and x['version']==r['strategyVersionSHA256']==s['strategyVersionSHA256']
        and x['symbol']==r['ticker']==s['ticker'] and x['idea']==r['ideaID']==s['ideaID']
        and not p.get('allowShort',p.get('AllowShort',False)),'wrong direction or scope')
    chart=json.loads(chart_bytes(db,raw,sig),parse_float=D)
    days=[d['day']for d in r['days']]
    ensure(chart['ticker']==x['symbol'] and days==[d['day']for d in chart['days']]==s['policy']['days'],'calendar')
    result={}
    for arm,key,m in [('base',PROFIT[0],1),('stress',PROFIT[1],2)]:
        states=[d['scenarios'][key]['formula'] for d in r['days']]
        fills=[(d.get('fills') or {}).get(key) for d in chart['days']]
        fee=amount(p.get('CommissionBP',p.get('commissionBP')))*m/10000
        trading,income=separate(days,states,x['symbol'],p.get('dividendArchiveSHA256'),r['totals'][key]['formula'])
        a=reconcile(days,trading,fills,fee)
        a['income']=str(income)
        ensure(a['closed']==x[arm]['closed'] and a['residual']==x[arm]['open'],'final holding')
        if not a['residual']:ensure(amount(a['realized'])+income==amount(x[arm]['net']),'final cash')
        result[arm]=a
    return result

def fmt(x):
    if x is None:return ''
    return format(amount(x).quantize(D('.0001'),rounding=ROUND_HALF_UP),'f').replace('.',',')

def run(src,out):
    rows=json.loads((src/'pairs.json').read_bytes());sums=Counter()
    errors=[];verified={};final=[];export=[];capital=[];purchases=[]
    with closing(readonly(REGISTRY))as db:
        db.execute('pragma query_only=on')
        for x in rows:
            a=None
            try:
                a=signed_fills(db,x)
            except (ValueError,KeyError,TypeError,ArithmeticError,RuntimeError,AssertionError)as err:
                errors.append((x['number'],x['symbol'],str(err)[:100]))
            if a:
                sums['verified']+=1
                sums['dividends']+=int(any(amount(arm['income'])!=0 for arm in a.values()))
                sums['negativeWithoutDividends']+=int(any(amount(x[k]['net'])-amount(a[k]['income'])<=0 for k in a))
                sums['over8TurnoverBase']+=int(a['base']['turnover8'])
                sums['over8TurnoverBoth']+=int(a['base']['turnover8'] and a['stress']['turnover8'])
                sums['verifiedOver8Capital']+=int(x['over8'])
                if x['advance']:verified[str(x['number'])+' '+x['symbol']]=a
            fields=[x['number'],x['revision'],x['symbol'],x['start'],x['end'],fmt(x['capital']),fmt(x['order'])]
            for arm in ('base','stress'):
                r=x[arm]
                fields+=[r['closed'],r['open'],fmt(r['net']),fmt(100*amount(r['net'])/amount(x['capital'])),
                     fmt(a[arm]['income']) if a else '',fmt(a[arm]['bought']) if a else '',fmt(a[arm]['turnoverPct']) if a and a[arm]['turnoverPct'] else '',fmt(r['first']),fmt(r['second']),fmt(r['exFive'])]
            fields+=['да' if a else 'нет','да' if x['over8'] else 'нет','да' if x['advance'] and a else 'нет']
            export.append(fields)
            if a and x['advance']:final.append(fields)
            if a and x['over8']:capital.append(fields)
            if a and a['base']['turnover8'] and a['stress']['turnover8']:purchases.append(fields)
    head=['Стратегия','Версия','Акция','С','По','Старт, ₽','Лимит, ₽']
    for arm in ('База','Стресс'):
        head+=[arm+' · '+s for s in ['Закрытия','Остаток, шт.','Чистыми с оценкой, ₽','К старту, %','Начислено дивидендов, ₽','Покупки закрытых, ₽','Закрытия без дивидендов к покупкам, %','Первая половина, ₽','Вторая половина, ₽','Без 5 лучших дней, ₽']]
    head+=['Исполнения сверены','База выше 8% старта','На проверку счёта']
    for name,items in [('positive',export),('candidates',final),('over8-capital',capital),('over8-purchases',purchases)]:
        with (out/(name+'.csv')).open('w',encoding='utf-8-sig')as fp:
            w=csv.writer(fp,delimiter=';',lineterminator='\n');w.writerow(head);w.writerows(items)
    sums['unverified']=len(errors)
    dump(out/'audit.json',dict(counts=sums,details=verified,exceptions=errors))
    print(sums,errors[:3],flush=True)
if __name__=='__main__':run(Path(sys.argv[1]),Path(sys.argv[2]))
