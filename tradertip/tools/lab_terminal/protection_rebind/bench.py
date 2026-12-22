"""Compile and compare derivatives only inside the private cleanup wrapper."""
from pathlib import Path
from runpy import run_path
import difflib
import json
import sys
import subprocess
import tempfile

HERE=Path(__file__).resolve().parent
OLD=HERE.parent/'protection_priority'
DOC=HERE.parents[2]/'docs/ui-audit/evidence/protection-rebind-2026-12-21'
previous=run_path(str(OLD/'driver.py'))
base,co,stage,prev,ensure=(previous[k] for k in ('base','co','stage','prev','ensure'))
source_id=previous['cancel']['source_id']
apply=run_path(str(HERE/'overlay.py'))['apply']
PRIOR=json.loads((base['DOC']/'candidate.json').read_bytes())


def prepare(w):
    src=stage.stage(w/'bound')
    ensure(source_id(prev['inventory'](src))==stage.SOURCE,'release source')
    previous['candidate'](src)
    original=prev['inventory'](src)
    ensure(source_id(original)==PRIOR['source'],'priority source')
    data={file:(src/file).read_text() for file in ['engine.go','engine_orders.go','engine_formula_reprice.go','engine_cycle.go','engine_lab_profit_lock.go']}
    names=apply(src)
    now=prev['inventory'](src)
    ensure(set(now)-set(original)=={'engine_protection_link.go'} and
           {k for k in now if now[k]!=original.get(k)}=={n+'.go' for n in names},'extra source changes')
    changes=''
    for name in names:
        f=name+'.go'
        changes+=''.join(difflib.unified_diff(data.get(f,'').splitlines(True),(src/f).read_text().splitlines(True),
                                        'a/'+f if f in data else '/dev/null','b/'+f))
    (w/'rebind.patch').write_text(changes)
    code=prev['compile_program'](src,base['env'](),w/'bound.dashboard')
    ensure(code not in (stage.BINARY,PRIOR['code']),'missing changes')
    (w/'bound/code').write_text(code)
    (w/'bound/inventory').write_text(source_id(now))
    print('Собран вариант со сверкой после перезапуска.',flush=True)


def tests(w,name='bound'):
    src=w/name/'source'
    files=prev['inventory'](src)
    for file in ('transition_fixture_test.go','transition_test.go'):
        files.pop(file,None)
    ensure(source_id(files)==(src.parent/'inventory').read_text(),'changed engine')
    co['fixture'](src)
    fixture=src/'transition_fixture_test.go'
    data=fixture.read_text()
    for a,b in [('bars.close > bars.open','bars.open < 99.95'),('position.age_seconds > 3600','bars.open > 100.005')]:
        ensure(data.count(a)==1,'fixture')
        data=data.replace(a,b)
    fixture.write_text(data)
    run_path(str(HERE/'fixture.py'))['install'](src)
    if name=='review':
        run_path(str(HERE/'observe.py'))['install'](src)
    prev['build_tests'](src,base['env'](),w/(name+'.test'))


if __name__=='__main__':
    {'prepare':prepare,'tests':tests,'observe':lambda w:tests(w,'review')}[sys.argv[1]](base['workspace']())
