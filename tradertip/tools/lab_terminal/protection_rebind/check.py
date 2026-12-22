"""Independent phase-level checks. Do not derive fills from placement outcomes."""
from pathlib import Path
import csv
import io
import json
from runpy import run_path
import sys

HERE=Path(__file__).resolve().parent
runner=run_path(str(HERE/'run.py'))
bench,stage,ensure,prior=(runner[k] for k in ('bench','stage','ensure','PRIOR'))
doc=bench['DOC']
priority=run_path(str(bench['OLD']/'check.py'))
check=priority['assert_result']
SUCCESS,ERROR,SKIP=(priority[k] for k in ('SUCCESS','ERROR','SKIP'))
LOCAL=set('missing-link broken-link broken-history broken-fills other-revision other-entry other-life'.split())
DAY=set('day-failed day-incomplete day-account day-changed day-ahead manual rebuy'.split())
BUY={'other-buy','buy-fee'}
SALE=set('other-sale lookup-account lookup-stale lookup-missing lookup-late lookup-price lookup-qty snapshot-account snapshot-position'.split())
BAD=LOCAL|DAY|BUY|SALE
BOOK={'thin','below','marketable','stale'}
FAIL_CANCEL={'lost','lost-after','unread'}
PRICES={'near':100.40,'far':99.90,'stop':97.90,'both':97.90}
PINS={
    'checks':('8da9965250a0596d78a01a0d8b58636924d6c8b5e9792bc33ff2a180d8a10420',
              '16618f2813acdb3aa6df3782d6ae68812d4baf78930f2ad97ff76148772e65bc',
              '3d226eb04545a391e2e13412670c197dd13ca487868fb5053add0d3424f461ca'),
    'review':('3a8c3c5e126470f77419554813b4c77eb35161e4f54258ed042e2cd39157b6c4','8855c1db6ca41bff8196071d58a86569a72d8c8759b6c1b1b13bc8f5409f3427','c03d702faf15eedbfce9cb7ab75a8156d174d698d27a04ecdb828b2c612c1a0c')
}


def expected(key,phase,review):
    path,mode=key.split('/')
    cold=mode.startswith('cold-') or key=='near/restart'
    mode=mode.removeprefix('cold-')
    stop=path=='stop'
    arm=phase=='arm'
    signal=phase=='signal'
    terminal=phase=='check'
    if not cold:
        original=prior['cases'][key]
        result=original[('arm','signal','later','check')[-len(original):].index(phase)].copy()
        result.update(LocalQty=result['Qty'],DayReads=0,Lookups=0,Sent=2+int(mode!='control' and result['NewFilled']>0),
                      MissingResponse=False,Link=mode!='control',NewActive=False)
    else:
        reads=int(not arm and not stop and mode not in BOOK|LOCAL)
        lookups=reads*(0 if mode in DAY else 1 if mode in BUY else 2)
        blocked=not stop and mode in BAD|BOOK|{'venue','reminder-unwritable'}
        cancel=not arm and not blocked
        uncertain=cancel and mode in FAIL_CANCEL
        sent=cancel and not uncertain and mode!='full'
        lost=sent and mode=='new-lost'
        extra=3 if mode=='new-stop-expire' and terminal else 0
        active=signal and mode in {'new-delay','new-partial','new-expire','new-partial-expire','new-stop-expire'}
        old=(2 if arm else 3) if mode=='partial-race' else 5 if cancel and mode=='full' else 0
        new=0
        if sent:
            if mode in ('new-stop-expire','new-partial-expire') or signal and mode=='new-partial':
                new=2
            elif mode not in ('new-expire','new-reject') and not (signal and mode=='new-delay'):
                new=5-old
        qty=5-old-new-extra
        local=5 if lost else qty
        cash=9499.75+(old*100.70+new*PRICES[path]+extra*97.90)*.9995
        reason='stop' if stop else 'formula'
        closed='' if local else 'lock' if old==5 else 'stop' if extra else reason
        candidates=outcomes=None
        if arm:
            candidates,outcomes=['entry','lock'],SUCCESS*2
        elif signal and mode!='broken-fills':
            candidates=[reason]
            outcomes=SKIP if mode in BOOK else ERROR if blocked or uncertain or lost else SUCCESS
        elif extra:
            candidates,outcomes=['stop'],SUCCESS
        result=dict(Active=not cancel or mode=='lost',Cancels=int(cancel),Candidates=candidates,Cash=cash,
                    Closed=closed,DayReads=reads,Frozen=uncertain or lost or not arm and mode=='broken-fills',
                    Link=arm or mode!='missing-link',LocalQty=local,Lookups=lookups,MissingResponse=lost,
                    NewActive=active,NewFilled=new,NewLimit=PRICES[path] if sent and not stop else 0.,
                    OldFilled=old,OldLimit=100.64,Outcomes=outcomes,PnL=cash-10000 if closed else 0.,
                    Qty=qty,Sent=2+int(sent)+int(bool(extra)),Suspended=stop and uncertain,
                    Verified=cancel and (not uncertain or not signal and mode!='lost'))
    if review:
        warning=(not arm and mode=='new-reject' or phase in ('later','check') and mode in ('new-expire','new-partial-expire')
                 or phase=='later' and mode=='new-stop-expire')
        result.update(Review=result['Qty'] if warning else 0,StopFilled=3 if terminal and mode=='new-stop-expire' else 0)
    return result


def validate(data,name,root=doc):
    review=name=='review'
    code,source,test=PINS[name]
    patch='review.patch' if review else 'rebind.patch'
    check(name,{k:v for k,v in data.items() if k!='cases'},dict(
        code=code,source=source,test=test,fixture='fb564cf301a3aaafc6fac102ec5da7b311af22b7543d5fac40ac30d2a79f1efe',
        priority=prior['code'],archive=stage.SOURCE_ARCHIVE,patch=stage.digest((root/patch).read_bytes()),
        native={'checks':196,'functions':81},executionAuthorized=False,installed=False,network=False,runs=2))
    cases=data['cases']
    keys=runner['REVIEW_CASES' if review else 'CASES']
    ensure(len(cases)==(91 if review else 89) and set(cases)==set(keys),'scenario set')
    for key,rows in cases.items():
        phases=(['arm'] if 'cold-' in key or key.endswith('/restart') else [])+['signal','later','check']
        ensure(len(rows)==len(phases),key+' incomplete')
        for phase,r in zip(phases,rows,strict=True):
            tag=key+' '+phase
            check(tag,r,expected(key,phase,review))
            stop=r.get('StopFilled',0)
            ensure(r['Qty']+r['NewFilled']+r['OldFilled']+stop==5,tag+' shares')
            gross=100.70*r['OldFilled']+PRICES[key.split('/')[0]]*r['NewFilled']+97.90*stop
            ensure(abs(r['Cash']-9499.75-gross*.9995)<1e-8,tag+' cash')
            ensure(r['Sent']<3 or (r['Cancels']==1 and r['Verified'] and not r['Active']),tag+' replacement')
            ensure(r['Closed'] and r['LocalQty']==0 or not r['Closed'] and r['LocalQty']>0,tag+' accounting')
    return cases


def compare(bound,review):
    for key,rows in bound.items():
        actual=[{k:v for k,v in r.items() if k not in ('Review','StopFilled')} for r in review[key]]
        ensure(runner['encode'](actual)==runner['encode'](rows),key+' altered decisions')


def table(rows):
    output=io.StringIO()
    writer=csv.writer(output,lineterminator='\n')
    writer.writerow('case phase day reads cancel confirmed sent oldFilled formulaOrStopFilled laterStopFilled qty localQty oldWorking newWorking frozen reviewShares closedBy pnl outcome'.split())
    for key,values in sorted(rows.items()):
        for phase,r in zip(('arm','signal','later','check')[-len(values):],values,strict=True):
            writer.writerow([key,phase,r['DayReads'],r['Lookups'],r['Cancels'],int(r['Verified']),r['Sent'],
                             r['OldFilled'],r['NewFilled'],r['StopFilled'],r['Qty'],r['LocalQty'],int(r['Active']),
                             int(r['NewActive']),int(r['Frozen']),r['Review'],r['Closed'],format(r['PnL'],'.6f') if r['Closed'] else '',
                             (r['Outcomes'] or [''])[-1]])
    return output.getvalue().encode()


def verify(mode):
    ensure(mode in ('saved','publish','replay','first'),'mode')
    root=bench['base']['workspace']() if mode in ('publish','replay') else doc
    priority['checked'](prior,'candidate')
    ensure(set(runner['FAULTS'])==BAD and len(BAD)==25,'faults')
    bound=validate(json.loads((root/'checks.json').read_bytes()),'checks',root)
    if mode=='first':
        print('Сверка 89 сценариев пройдена.')
        return
    review=validate(json.loads((root/'review.json').read_bytes()),'review',root)
    compare(bound,review)
    files={f:(root/f).read_bytes() for f in ('checks.json','review.json','rebind.patch','review.patch')}
    files['phases.csv']=table(review)
    for f,raw in files.items():
        if mode=='publish' and not (doc/f).exists():
            (doc/f).write_bytes(raw)
        ensure((doc/f).read_bytes()==raw,f+' changed')
    print('89 общих сценариев совпали. Сверены 91 сценарий и 328 этапов с диагностикой.')


if __name__=='__main__':
    verify(sys.argv[1] if sys.argv[1:] else 'saved')
