"""Restart with a synthetic broker for every phase. Preserve only anonymous outcomes."""
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path
from runpy import run_path
import json
import tempfile
import sys

HERE=Path(__file__).resolve().parent
bench=run_path(str(HERE/'bench.py'))
base,co,stage,prev,ensure,OLD,PRIOR=(bench[k] for k in ('base','co','stage','prev','ensure','OLD','PRIOR'))
regression=run_path(str(OLD/'regression.py'))['regression']
FAULTS=('missing-link broken-link broken-history broken-fills other-revision other-entry other-life '
        'day-failed day-incomplete day-account day-changed day-ahead manual rebuy '
        'other-buy buy-fee other-sale lookup-account lookup-stale lookup-missing lookup-late lookup-price lookup-qty '
        'snapshot-account snapshot-position').split()
NEW='new-reject new-delay new-partial new-expire new-partial-expire new-lost'.split()
EXTRA={
    'near':FAULTS+NEW+'partial-race full lost lost-after unread thin below stale marketable venue'.split(),
    'far':'cancel missing-link other-entry manual rebuy lookup-account partial-race'.split(),
    'stop':'missing-link partial-race lost'.split(),
}
CASES=sorted(PRIOR['cases'])+[path+'/cold-'+v for path,modes in EXTRA.items() for v in modes]


REVIEW_CASES=CASES+['near/cold-reminder-unwritable','near/cold-new-stop-expire']


def run(w,key,name='bound'):
    path,mode=key.split('/')
    phases=(('arm',) if mode=='restart' or mode.startswith('cold-') else ())+('signal','later','check')
    with tempfile.TemporaryDirectory(dir=w,prefix='isolated-') as folder:
        account=Path(folder)
        sealed={}
        results=[]
        for phase in phases:
            ensure(co['run_step'](w,account,name,phase,path,mode,(w/name/'code').read_text())==phase,'phase')
            ensure(all(file.read_bytes()==raw for file,raw in sealed.items()),'sealed record changed')
            segment=account/('segment-'+phase)
            sealed.update({p:p.read_bytes() for p in segment.iterdir() if p.is_file()})
            ensure(segment/'events.jsonl' in sealed,'missing journal')
            results.append(json.loads((account/'result.json').read_text()))
        return results


def batch(w,cases,name='bound'):
    def job(key):
        try:
            result=run(w,key,name)
        except Exception as error:
            print('ERROR',key,type(error).__name__,flush=True)
            return None
        sig,last=result[-3],result[-1]
        print(key,sig['DayReads'],sig['Lookups'],sig['Cancels'],sig['Outcomes'][-1:] if sig['Outcomes'] else '-',
              last['Qty'],last['LocalQty'],last['Frozen'],last['Closed'] or '-',flush=True)
        return result
    with ThreadPoolExecutor(max_workers=3) as pool:
        rows=dict(zip(cases,pool.map(job,cases),strict=True))
    ensure(all(rows.values()),'failed cases')
    return rows


def encode(doc):
    return (json.dumps(doc,indent=2,sort_keys=True,allow_nan=False)+'\n').encode()


def full(w,name='bound'):
    is_review=name=='review'
    cases=REVIEW_CASES if is_review else CASES
    dest='review' if is_review else 'checks'
    variant='review' if is_review else 'rebind'
    code=(w/name/'code').read_text()
    source=(w/name/'inventory').read_text()
    ensure(stage.digest((w/(name+'.dashboard')).read_bytes())==code,'program')
    files=prev['inventory'](w/name/'source')
    test=files.pop('transition_test.go')
    fixture=files.pop('transition_fixture_test.go')
    ensure(bench['source_id'](files)==source,'source')
    native=regression(w,name,code)
    print(native,flush=True)
    ensure(native==dict(functions=81,checks=196),'native')
    rows=batch(w,cases,name)
    ensure(encode(rows)==encode(batch(w,cases,name)),'different repeated results')
    report=dict(cases=rows,code=code,source=source,fixture=fixture,test=test,priority=PRIOR['code'],archive=stage.SOURCE_ARCHIVE,
                patch=stage.digest((w/(variant+'.patch')).read_bytes()),native=native,runs=2,installed=False,executionAuthorized=False,network=False)
    (w/(dest+'.json')).write_bytes(encode(report))
    print('Повторы совпали',len(rows),sum(map(len,rows.values())),flush=True)


if __name__=='__main__':
    w=base['workspace']()
    name='review' if sys.argv[1:2]==['review'] else 'bound'
    args=sys.argv[2:] if name=='review' else sys.argv[1:]
    if args:
        for k,v in batch(w,args,name).items():
            print(k,[(r.get('Review'),r.get('StopFilled')) for r in v])
    else:
        full(w,name)
