"""Repeat both controls and actual SDK paths with private cash and order books."""
from concurrent.futures import ThreadPoolExecutor
from runpy import run_path
from pathlib import Path
import json
import sys

HERE=Path(__file__).resolve().parent
build=run_path(str(HERE/'build.py'))
base,prev,ensure,stage,REF,DOC=(build[k] for k in ('base','prev','ensure','stage','REF','DOC'))
old=run_path(str(build['OLD']/'run.py'))
encode=old['encode']
native=['native-good','native-untyped','native-market','native-point-market','point-only']
timing=['bid-fell','bid-rose','bid-thin','bid-stale','bid-clock','bid-other','bid-lot','bid-error','bid-timeout',
        'lookup-slow','cancel-slow']
wire='ordinary expire cancel fill second immediate actual-reject malformed-reject changed_fee newer no_day before late no_stages amount other_type changed_request'.split()
extra=['near/cold-'+k for k in native+timing]+['near/cold-new-wire-'+k for k in wire]
extra+=['near/new-wire-'+k for k in ('ordinary','second','actual-reject','no_day','cancel')]
prior=['near/cold-'+k for k in native+['bid-fell','bid-rose','cancel-slow','lookup-slow','new-wire-ordinary']]+[k for k in extra if '/new-wire-' in k]
CASES={'prior':prior,'delivery':old['REVIEW_CASES']+extra}


def run(w,name,keys):
    def execute(k):
        try:
            rows=old['run'](w,k,name)
        except Exception as e:
            print('ERROR',k,type(e).__name__,flush=True)
            return None
        x,z=rows[-3],rows[-1]
        print(name,k,' '.join(str(int(x[f])) for f in ('DayReads','DayTyped','Lookups','LookupTyped','Requotes','Cancels',
              'Posts','ByRequest','ByDay','ByExchange','NewFilled','Qty','LocalQty','Frozen','Review')),
              'end',z['Qty'],z['LocalQty'],z['Frozen'],z['Review'],z['Closed'],flush=True)
        return rows
    with ThreadPoolExecutor(max_workers=3) as pool:
        results=dict(zip(keys,pool.map(execute,keys),strict=True))
    ensure(all(results.values()),'incomplete matrix')
    return results


def full(w,name):
    code=(w/name/'code').read_text()
    src=(w/name/'inventory').read_text()
    files=prev['inventory'](w/name/'source')
    tests={f:files.pop(f) for f in ('transition_test.go','transition_fixture_test.go','internal/broker/delivery_fixture.go')}
    ensure(build['source_id'](files)==src and stage.digest((w/(name+'.dashboard')).read_bytes())==code,'build')
    regression=old['regression'](w,name,code)
    print('native',regression,flush=True)
    ensure(regression==REF['native'],'native')
    keys=CASES[name]
    results=run(w,name,keys)
    ensure(encode(results)==encode(run(w,name,keys)),'non-repeatable')
    doc=dict(variant=name,cases=results,runs=2,source=src,code=code,base=REF['code'],archive=stage.SOURCE_ARCHIVE,
        tests=tests,native=regression,installed=False,network=False,executionAuthorized=False)
    (w/(name+'.json')).write_bytes(encode(doc))
    print('Повторы совпали',name,len(keys),sum(len(x) for x in results.values()),flush=True)


if __name__=='__main__':
    name,*keys=sys.argv[1:]
    ensure(name in CASES,'variant')
    w=base['workspace']()
    if keys:
        run(w,name,keys)
    else:
        full(w,name)
