"""Compare independent runs of the same release and test-only limit change."""
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path
import json
import runpy
import sys

HERE=Path(__file__).resolve().parent
driver=runpy.run_path(str(HERE/'driver.py'))
base=driver['base']
stage,ensure=driver['stage'],driver['ensure']
regression=runpy.run_path(str(HERE/'regression.py'))['regression']
COMMON='control cancel partial-race full lost lost-after unread'
CASES = {
    'near':COMMON+' wait expire partial-expire early fill thin stale marketable below venue restart',
    'far':COMMON,
    'stop':COMMON+' restart',
    'both':'control cancel partial-race full lost',
}
VARIANTS=('probe','candidate')


def batches(w,name,n):
    todo=[(path,mode) for path,modes in CASES.items() for mode in modes.split()]
    def execute(pair):
        path,mode=pair
        result=driver['run'](w,name,path,mode)
        first,last=result[-3],result[-1]
        print(name,n,path,mode,first['Candidates'],first['Outcomes'][-1:] if first['Outcomes'] else '-',
              last['Closed'] or '-',last['Qty'],last['Cancels'],last['Frozen'],flush=True)
        return result
    with ThreadPoolExecutor(max_workers=3) as pool:
        records=dict(zip(('/'.join(v) for v in todo),pool.map(execute,todo),strict=True))
    return dict(cases=records,variant=name)


def encode(report):
    return (json.dumps(report,indent=2,sort_keys=True,allow_nan=False)+'\n').encode()


def collect(w,name):
    ensure(name in VARIANTS,'variant')
    src=w/name/'source'
    binary='reader' if name=='probe' else name
    code=(w/name/'code').read_text()
    version=(w/name/'inventory').read_text()
    ensure(stage.digest((w/(binary+'.dashboard')).read_bytes())==code,'program mismatch')
    ensure((code==stage.BINARY)==(version==stage.SOURCE)==(name=='probe'),'release')
    files=driver['prev']['inventory'](src)
    ensure(files.pop('transition_test.go')==stage.digest((HERE/'priority_test.go.in').read_bytes()),'stale tests')
    files.pop('transition_fixture_test.go')
    ensure(driver['cancel']['source_id'](files)==version,'source mismatch')
    native=regression(w,name,code)
    ensure(native==dict(functions=81,checks=196),'regression coverage')
    print(name,native,flush=True)
    report=batches(w,name,1)
    ensure(encode(report)==encode(batches(w,name,2)),'different results')
    report.update(code=code,source=version,archive=stage.SOURCE_ARCHIVE,patch=stage.digest((HERE/'priority.patch').read_bytes()),
                  native=native,runs=2,installed=False,executionAuthorized=False,network=False)
    (w/(name+'.json')).write_bytes(encode(report))
    print('matched',name,len(report['cases']),flush=True)


if __name__=='__main__':
    for name in sys.argv[1:] or VARIANTS:
        collect(base['workspace'](),name)
