"""Independent expectations for the synthetic accounts and the recorded week."""
import csv
import io
import json
import math
from pathlib import Path
import runpy
import sys
import subprocess

HERE=Path(__file__).resolve().parent
matrix=runpy.run_path(str(HERE/'matrix.py'))
base,stage,ensure=(matrix[k] for k in ('base','stage','ensure'))
DOC=base['DOC']
CODE='c60cdd5005b8a9adcc436847baaaf16a8637651e28cecfb6b3ba0c306c589521'
SOURCE='99a7c6f1eac8c6cf1b8dc0d8daa2368b60604b7e140f5874efcda80c59d64954'
UNAVAILABLE={'thin','stale','marketable','below','restart'}
UNKNOWN={'lost','lost-after','unread'}
SUCCESS=['placement_attempt','placement_returned_success']
ERROR=['placement_attempt','placement_returned_error']
SKIP=['working_order_deduplicated']


def assert_result(tag,actual,expected):
    ensure(actual.keys()==expected.keys(),tag+' fields')
    for k,v in expected.items():
        value=actual[k]
        if isinstance(v,float):
            ensure(type(value) in (int,float) and math.isclose(value,v,rel_tol=0,abs_tol=1e-8),tag+' '+k)
        else:
            ensure(type(value)==type(v) and value==v,tag+' '+k+' expected '+str(v)+' got '+str(value))


def expect(name,path,mode,phase):
    control=mode=='control'
    stop=path in ('stop','both')
    new=path=='near' and name=='candidate' and mode not in UNAVAILABLE and not control
    try_cancel=not control and (path!='near' or new and mode!='venue')
    failed=try_cancel and mode in UNKNOWN
    old=2 if mode.startswith('partial') else 0
    reason='stop' if stop else 'formula'
    before=['entry'] if control else ['entry','lock']
    if phase=='arm':
        return dict(OldLimit=100.64,NewLimit=0.,Cash=9499.75,PnL=0.,OldFilled=0,NewFilled=0,Qty=5,
                    Cancels=0,Active=True,Verified=False,Frozen=False,Suspended=False,
                    Candidates=before,Outcomes=SUCCESS*2,Closed='')
    if mode=='restart':
        before=[]
    outcome=SUCCESS
    if new and mode=='venue' or failed and (stop or new):
        outcome=ERROR
    elif not control and not try_cancel or path=='far' and mode in UNKNOWN|{'full'}:
        outcome=SKIP
    active=not control and (not try_cancel or failed and mode=='lost')
    verified=try_cancel and not failed
    submit=control or try_cancel and not failed and mode!='full'
    if try_cancel and mode=='partial-race':
        old=3
    if try_cancel and mode=='full':
        old=5
    candidates=before+[reason]
    outcomes=SUCCESS*len(before)+outcome
    if phase!='signal':
        candidates=outcomes=None
        if failed and mode!='lost':
            verified=True
        if active and mode in ('expire','partial-expire','early','fill'):
            active=False
            verified=True
            if mode=='early':
                submit=True
                if phase=='later':
                    candidates=['formula']
                    outcomes=SUCCESS
            if mode=='fill':
                old=5
    sold=5-old if submit else 0
    remaining=5-old-sold
    price={'near':100.40,'far':99.90,'stop':97.90,'both':97.90}[path]
    cash=9499.75+(old*100.70+sold*price)*.9995
    return dict(OldLimit=0. if control else 100.64,NewLimit=price if sold and not stop else 0.,
                Cash=cash,PnL=0. if remaining else cash-10000,OldFilled=old,NewFilled=sold,Qty=remaining,
                Cancels=int(try_cancel),Active=active,Verified=verified,Frozen=failed,Suspended=failed and stop,
                Candidates=candidates,Outcomes=outcomes,Closed=reason if sold else 'lock' if old==5 else '')


def checked(report,name):
    code,src=(stage.BINARY,stage.SOURCE) if name=='probe' else (CODE,SOURCE)
    assert_result(name,{k:v for k,v in report.items() if k!='cases'},dict(variant=name,code=code,source=src,
        archive=stage.SOURCE_ARCHIVE,patch=stage.digest((HERE/'priority.patch').read_bytes()),
        native=dict(functions=81,checks=196),runs=2,installed=False,executionAuthorized=False,network=False))
    rows=report['cases']
    expected={p+'/'+m for p,modes in matrix['CASES'].items() for m in modes.split()}
    ensure(set(rows)==expected and len(expected)==38,'scenarios')
    for case,results in rows.items():
        path,mode=case.split('/')
        phases=(['arm'] if mode=='restart' else [])+['signal','later','check']
        for data,phase in zip(results,phases,strict=True):
            assert_result(' '.join((name,case,phase)),data,expect(name,path,mode,phase))
    return rows


def table(baseline,candidate):
    result=[]
    for case,rows in sorted(baseline.items()):
        path,mode=case.split('/')
        record={'path':path,'mode':mode}
        for label,items in [('r807',rows),('candidate',candidate[case])]:
            signal,last=items[-3],items[-1]
            def add(key,value):
                record[label+'_'+key]=value
            add('outcome',signal['Outcomes'][-1])
            add('cancel',signal['Cancels'])
            add('verifiedAtSignal',int(signal['Verified']))
            add('oldFilled',last['OldFilled'])
            add('newFilled',last['NewFilled'])
            add('newLimit',last['NewLimit'] if last['NewFilled'] else '')
            add('remaining',last['Qty'])
            add('active',int(last['Active']))
            add('hold',int(last['Frozen']))
            add('closedBy',last['Closed'])
            add('pnl',format(last['PnL'],'.6f') if last['Closed'] else '')
        result.append(record)
    out=io.StringIO()
    writer=csv.DictWriter(out,fieldnames=list(result[0]),lineterminator='\n')
    writer.writeheader()
    writer.writerows(result)
    return out.getvalue().encode()


def verify(mode):
    fresh=mode in ('publish','replay')
    root=base['workspace']() if fresh else DOC
    files={name+'.json':(root/(name+'.json')).read_bytes() for name in matrix['VARIANTS']}
    reports={name:checked(json.loads(files[name+'.json']),name) for name in matrix['VARIANTS']}
    files['comparison.csv']=table(reports['probe'],reports['candidate'])
    verifier=[sys.executable,'-IB',str(HERE/'week.py')]
    if fresh:
        files['week.csv']=subprocess.check_output(verifier)
    else:
        subprocess.run(verifier+['--saved'],check=True)
    for name,body in files.items():
        if mode=='publish':
            DOC.mkdir(parents=True,exist_ok=True)
            with (DOC/name).open('xb') as f:
                f.write(body)
        ensure((DOC/name).read_bytes()==body,'different publication '+name)
    print('Проверены 20 закрытий, 38 сценариев в каждой версии, по два прогона.')


if __name__=='__main__':
    ensure(sys.argv[1:] in ([],['publish'],['replay']),'mode')
    verify(sys.argv[1] if len(sys.argv)>1 else 'check')
