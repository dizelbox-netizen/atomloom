"""Validate the saved week without requiring access to the running account."""
from pathlib import Path
from decimal import Decimal as D
import csv,io,json,sys
sys.path.insert(0,str(Path(__file__).resolve().parent))
from review import DOC,EV,DATA,SOURCE,at,ensure,FORWARD,START,CUT


def read(folder,name):
    return json.loads((folder/(name+'.json')).read_bytes())


def summary():
    w=read(DOC,'week')
    new=read(DOC,'forward')
    before=read(DATA,'trades')['cases']
    budget=read(DOC,'budget')
    for data in [w,new,budget]:
        ensure(data['source']==SOURCE and data['executionAuthorized'] is False,'wrong source')
    ensure(at(new['start'])==FORWARD<=at(new['cut']) and new['state']=='no_exposure' and not new['rows']
           and not any(new['counts'].values()) and new['closed']==new['openPositions']==new['workingOrders']==0
           and not new['runtime']['reviewValuation'] and new['runtime']['preopenPending'],'unexpected new sample')
    ensure(budget['race'] and not budget['network'] and budget['checks']==74 and not budget['installed'] and
           budget['waitingCases']==['submit','rebound_auto','rebound_profit'],'test program')
    ensure(w['control'] and not new['control'] and at(w['start'])==START and at(w['cut'])==CUT<FORWARD and
           len(before)==len(w['rows'])==w['closed']==20 and w['qaExcluded']==5 and not w['excludedMultiEvent'],'wrong population')
    for x in (w,new):
        ensure(not x['validatedOOS'] and all(x[k] is None for k in
               ['checkedMinutes','evaluatedMinutes','coveragePercent','brokerLinkByID']),'unproven coverage')
    for key,col in [('profitAfterFees','net'),('fees','fees')]:
        ensure(sum(D(x[col]) for x in before)==D(w[key]),'different cash')
    loss={}
    with (EV/'protection-decline-2026-12-20/positions.csv').open() as f:
        for line in csv.DictReader(f):
            ensure(loss.setdefault(int(line['index']),line['group'])==line['group'],'category changed')
    for key,value in w['counts'].items():
        ensure(value==sum(p['counts'][key] for p in w['rows']),'wrong count '+key)
    for p,x in zip(w['rows'],before,strict=True):
        ensure(all(x[k]==p[k] for k in ('index','ticker','exit')) and p['exposure']=='settled'
               and not p['issues'] and p['priced'] is None and p['evaluated'] is None,'unexpected position')
        c=p['counts']
        ensure(c['candidateCount']==c['attempted']==c['accepted']==c['bracketed']==1 and
               c['protectiveCount']==int(x['exit'] in ('profitLock','rescue')),'unexpected outcomes')
        ensure(c['wall']==c['traded']+c['silent']+c['missing'] and
               c['traded']==c['within']+c['straddledOnly']+c['absent'] and c['overlap']==c['within']+c['straddledOnly']
               and len(p['unmatched'])==c['absent']==len(set(r['minuteEnd'] for r in p['unmatched']))
               and sum(r['duringSubmission'] for r in p['unmatched'])==c['sendingWithoutOverlap'],'accounting of minutes')
    bars=read(DATA,'minutes')
    extra=read(DOC,'late')
    ensure(sum(map(len,bars))==w['originalTradedMinutes']==3920 and
           len(extra)==w['counts']['traded']-3920==11 and w['rows'][-1]['beforeLateBars']['traded']==215,'new bars')
    seq=bars[-1]+extra
    paid=D(before[-1]['paid'])/before[-1]['qty']
    trace=read(DOC,'extended')
    ensure([at(r[0]) for r in seq]==sorted(set(at(r[0]) for r in seq)) and
           max(D(r[1]) for r in seq)<paid*D('1.01') and min(D(r[2]) for r in seq)>paid*D('.995')
           and len(seq)==trace['Minutes']==trace['Count']['lock.waiting']==226 and not trace['Signal'],'shifted trigger')
    lines=[]
    for name,test in [('all',lambda x:True),('loss',lambda x:D(x['net'])<0),('win',lambda x:D(x['net'])>0),
                      ('noRebound',lambda x:loss[x['index']]=='noRebound'),
                      ('lossAfterUpdate',lambda x:x['index']>=13 and D(x['net'])<0)]:
        selected=[(p,x) for p,x in zip(w['rows'],before,strict=True) if test(x)]
        totals={k:sum(p['counts'][k] for p,x in selected) for k in w['counts']}
        lines.append(dict(group=name,positions=len(selected),netRub=sum(D(x['net']) for p,x in selected),**totals))
    out=io.StringIO()
    writer=csv.DictWriter(out,fieldnames=lines[0].keys(),lineterminator='\n')
    writer.writeheader()
    writer.writerows(lines)
    return out.getvalue().encode()


if __name__=='__main__':
    data=summary()
    path=DOC/'groups.csv'
    if sys.argv[1:]==['--save']:
        with path.open('xb') as f:
            f.write(data)
    else:
        ensure(not sys.argv[1:] and data==path.read_bytes(),'summary changed')
    print('Сверены 20 закрытий, обе версии архива минут и граница новой недели.')
