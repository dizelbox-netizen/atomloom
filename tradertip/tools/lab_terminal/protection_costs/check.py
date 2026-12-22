"""Correct the weekly diagnostic using execution.Default and independent Decimal prices."""
from decimal import Decimal as D, ROUND_FLOOR
from hashlib import sha256
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
from unittest.mock import patch

HERE=Path(__file__).resolve().parent
sys.path.insert(0,str(HERE.parent/'protection_cycle'))
import audit
import review
from weekly_capture import ROOT, DATA, ensure, write, at, M

DOC=DATA.parent/'protection-costs-2026-12-20'
TIME=DATA.parent/'protection-coverage-2026-12-20'
PROTOCOL='eabbaadc35d941dde996764bb47fefc945ddbbafbf2f8ce11559ac90028dadb2'
RATE=D('.0005')


def build(root):
    audit.checked(audit.RELEASE/'dashboard-r807-source.tar.gz',audit.SOURCE_ARCHIVE)
    for mode in ('original','patched'):
        d=root/mode
        d.mkdir()
        tree=audit.stage(d/'reader')
        if mode=='patched':
            for f in (audit.baseline.HERE/'protection.patch',audit.HERE/'cycle.patch'):
                subprocess.run(['git','apply','--whitespace=error',str(f)],cwd=tree,check=True)
        shutil.copyfile(HERE/'week_test.go.in',tree/'proactive_week_test.go')
        subprocess.run(['go','test','-c','-race','-trimpath','-p','2','-mod=readonly','-o',str(d/'replay.test'),'.'],
                       cwd=tree,env=audit.baseline.ENV,check=True,timeout=600)


def prices(last,tick,from_bid):
    down=lambda p: (p/tick).to_integral_value(rounding=ROUND_FLOOR)*tick
    bid=down(last*(1-RATE))
    return bid,down(bid*(1-RATE) if from_bid else last*(1-2*RATE))


def net(t,px):
    return px*t['qty']*(1-RATE)-D(t['paid'])*(1+RATE)


def run(d,trades,bars,from_bid):
    payload=[dict(Opened=t['opened'],Closed=t['closed'],Paid=float(t['paid']),Qty=t['qty'],Tick=float(t['tick']),
                  FromBid=from_bid,Bars=[dict(End=end,High=float(h),Close=float(c)) for end,h,c,_ in seq])
             for t,seq in zip(trades,bars,strict=True)]
    policy='(version 1)(allow default)(deny network*)(deny file-write*)'
    p=subprocess.run(['/usr/bin/sandbox-exec','-p',policy,str(d/'replay.test'),'-test.run=^TestWeekTrace$','-test.v'],
        cwd=d,env=dict(PATH='/usr/bin:/bin',GOMAXPROCS='2',TMPDIR=str(d)),input=json.dumps(payload),
        text=True,capture_output=True,timeout=120)
    ensure(p.returncode==0 and '--- PASS: TestWeekTrace ' in p.stdout and 'DATA RACE' not in p.stderr,'test failed')
    result,=[json.loads(s[5:]) for s in p.stdout.splitlines() if s.startswith('week ')]
    for t,seq,r in zip(trades,bars,result,strict=True):
        quotes=r.pop('Quotes')
        ensure(r['Minutes']==len(seq)==len(quotes),'minute count')
        first=r['First'].get('signal')
        ensure(bool(r['Signal'])==bool(first),'signal time')
        checked=False
        for b,pair in zip(seq,quotes,strict=True):
            bid,limit=prices(D(b[2]),D(t['tick']),from_bid)
            ensure([bid,limit]==[D(str(x)) for x in pair],'price mismatch')
            if first and at(b[0])==at(first):
                ensure(not checked and D(str(r['FirstLimit']))==limit and abs(net(t,limit)-D(str(r['FirstNet'])))<D('1e-7'),
                       'signal price or net')
                checked=True
        ensure(checked==bool(first),'unmatched signal')
    return result


def signal(trace):
    if trace['Signal']:
        return dict(kind=trace['Signal'],at=trace['First']['signal'],limit=trace['FirstLimit'])


def attempts(t,tr,seq,from_bid):
    if D(t['net'])>=0 or not tr['Signal']:
        return []
    when=at(tr['First']['signal'])
    limit=D(str(tr['FirstLimit']))
    day=when.date()
    path=ROOT/'ai_strategy_data/raw'/day.strftime('%Y/%m/%d')/(t['ticker']+'.txt')
    ensure(path.resolve()==path,'unexpected candle path')
    known={at(b[0]):b for b in seq}
    answer=[]
    for delay in (2,5):
        start=when+M*delay
        end=start+M
        ensure(start.date()==day and end<=at(t['closed']),'outside trade')
        bar=known.get(end)
        attempt=dict(index=t['index'],ticker=t['ticker'],delay=delay,signal=when.isoformat(),source=start.isoformat(),
                     limit=limit,netAtLimit=net(t,limit),actual=D(t['net']),minVolume=20*t['qty'])
        if bar is None:
            attempt['result']='no_traded_minute'
        else:
            raw,=[row.split('\t') for row in path.read_text(encoding='utf-8-sig').splitlines()
                  if at(row.split('\t',1)[0])==start]
            o,h,l,c,v=map(D,raw[1:6])
            ensure(0<l<=min(o,c)<=max(o,c)<=h and h==D(bar[1]) and c==D(bar[2]) and v==bar[3]
                   and raw[6].startswith('@raw:') and json.loads(raw[6][5:])==dict(schema='raw_ohlcv_shares_v2',intervalMinutes=1),
                   'changed raw bar')
            _,px=prices(o,D(t['tick']),from_bid)
            allowed=px>=limit and v>=attempt['minVolume']
            attempt.update(open=o,volume=v,adjusted=px,priceOK=px>=limit,volumeOK=v>=attempt['minVolume'],
                           result='model_fill' if allowed else 'expired',net=net(t,px) if allowed else None)
        answer.append(attempt)
    return answer


def explain(dest,total):
    path=dest/'index.html'
    html=path.read_text()
    detail='''const order=exits.positions[i].current;
 if(order){
   detail+=' Расчётный лимит '+fmt(order.limit,3)+' ₽. Результат по лимиту '+money(exits.positions[i].atLimit)+' с комиссиями.';
   const trials=exits.attempts.filter(x=>x.index===r.index);
   if(trials.length){
     detail+=' При задержке '+trials.map(a=>a.delay+' мин цена '+fmt(a.adjusted,3)+' ₽').join(', при ')+'.';
     if(trials.every(a=>a.result==='expired' && !a.priceOK)){
       detail+=' В обоих случаях цена ниже лимита.';
       if(trials.every(a=>!a.volumeOK))detail+=' Объём '+trials.map(a=>fmt(a.volume,0)).join(' и ')+' шт. при минимуме '+trials[0].minVolume+' шт. в модели.';
     }
   }
 }
 if(!r.highCoversFees)'''
    note='''<p>Для модельной цены продажи вычтены полуспред 0,05% и проскальзывание 0,05%. Цену округлили вниз до биржевого шага. Проверка исполнения учитывает не более 5% объёма минуты. Данные о спросе за каждую минуту недоступны. В итогах сверху только фактические продажи.</p>'''
    for marker,value in [('const data=', 'const exits='+json.dumps(total['variants']['last'],default=str)+';\nconst data='),
                         ('if(!r.highCoversFees)',detail),('</footer>',note+'</footer>')]:
        ensure(html.count(marker)==1,'page changed')
        html=html.replace(marker,value)
    path.write_text(html)


def analyze(root,dest):
    ensure(sha256((DOC/'PROTOCOL.md').read_bytes()).hexdigest()==PROTOCOL,'protocol changed')
    trades=audit.read('trades.json')['cases']
    old=audit.read('trace.json')
    minutes=audit.read('minutes.json')
    clocks=json.loads((TIME/'intervals.json').read_bytes())['rows']
    cases={'full':minutes}
    for name in ('decision','within','overlap'):
        cases[name]=[[b for j,b in enumerate(seq) if j in keep] for seq,keep in zip(minutes,
            [(set(range(c['minutes']))-{v['index'] for v in c['unmatched']}) if name=='decision' else set(c[name])
             for c in clocks],strict=True)]
    total=dict(protocol=PROTOCOL,executionAuthorized=False,validatedOOS=False,variants={})
    for method in ('last','bid'):
        from_bid=method=='bid'
        shots={}
        for name,bars in cases.items():
            a,b=[run(root/m,trades,bars,from_bid) for m in ('original','patched')]
            ensure(a==b,'patch changed result')
            shots[name]=a
            print(method,name,sum(len(s) for s in bars),flush=True)
        full=shots['full']
        details=[]
        for i,(t,tr,prior,series) in enumerate(zip(trades,full,old,minutes,strict=True)):
            item=dict(index=i+1,ticker=t['ticker'],loss=D(t['net'])<0,prior=signal(prior),current=signal(tr),
                      category=review.classify(t,tr),priorCategory=review.classify(t,prior),
                      subsetChanges={k:signal(s[i]) for k,s in shots.items() if signal(s[i])!=signal(tr)})
            if tr['Signal']:
                item['atLimit']=net(t,D(str(tr['FirstLimit'])))
                item['priorAtLimit']=net(t,D(str(prior['FirstLimit']))) if prior['Signal'] else None
            details.append(item)
        total['variants'][method]=dict(positions=details,
            attempts=[r for t,tr,series in zip(trades,full,minutes,strict=True) for r in attempts(t,tr,series,from_bid)])
        write(dest/('trace.json' if not from_bid else 'bid.json'),full)
    read=review.read
    with patch.object(review,'read',lambda key: json.loads((dest/'trace.json').read_bytes()) if key=='trace' else read(key)):
        review.export(dest)
    explain(dest,total)
    write(dest/'results.json',total)


if __name__=='__main__':
    os.umask(0o077)
    with tempfile.TemporaryDirectory(dir='/private/tmp',prefix='tt-costs.') as d:
        build(Path(d))
        analyze(Path(d),Path(sys.argv[1]))
