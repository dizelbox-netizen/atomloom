"""Rebuild the pinned experiment, then inject only an offline transport."""
from pathlib import Path
from runpy import run_path
import json
import difflib
import subprocess
import sys

HERE=Path(__file__).resolve().parent
OLD=HERE.parent/'protection_rebind'
LOST=HERE.parent/'protection_lost'
old=run_path(str(OLD/'bench.py'))
base,prev,stage,ensure,source_id=(old[k] for k in ('base','prev','stage','ensure','source_id'))
REF=json.loads((old['DOC']/'review.json').read_bytes())
DOC=old['DOC'].parent/'protection-delivery-2026-12-21'


def build(w,name):
    ensure(name in ('prior','delivery'),'version')
    src=stage.stage(w/name)
    ensure(source_id(prev['inventory'](src))==stage.SOURCE,'source')
    for p in (old['OLD']/'priority.patch',old['DOC']/'rebind.patch',old['DOC']/'review.patch'):
        subprocess.run(['git','apply','--whitespace=error','-'],input=p.read_bytes(),cwd=src,check=True)
    files=prev['inventory'](src)
    ensure(source_id(files)==REF['source'],'prior source')
    if name=='delivery':
        original=run_path(str(HERE/'overlay.py'))['install'](src)
        updated=prev['inventory'](src)
        ensure(set(files)<=set(updated) and set(original)=={f for f,x in updated.items() if x!=files.get(f)},'source drift')
        delta=''.join(''.join(difflib.unified_diff(v.splitlines(True),(src/f).read_text().splitlines(True),
                          'a/'+f if v else '/dev/null','b/'+f)) for f,v in sorted(original.items()))
        (w/'delivery.patch').write_text(delta)
        files=updated
    code=prev['compile_program'](src,base['env'](),w/(name+'.dashboard'))
    ensure((code==REF['code'])==(name=='prior'),'binary mismatch')
    (src.parent/'code').write_text(code)
    (src.parent/'inventory').write_text(source_id(files))
    print('Проверена сборка',name,flush=True)


def tests(w,name):
    ensure(name in ('prior','delivery'),'variant')
    src=w/name/'source'
    files=prev['inventory'](src)
    for f in ['transition_fixture_test.go','transition_test.go','internal/broker/delivery_fixture.go']:
        files.pop(f,None)
    ensure(source_id(files)==(src.parent/'inventory').read_text(),'engine drift')
    old['co']['fixture'](src)
    fixture=src/'transition_fixture_test.go'
    data=fixture.read_text().replace('bars.close > bars.open','bars.open < 99.95').replace(
        'position.age_seconds > 3600','bars.open > 100.005')
    fixture.write_text(data)
    for f in ('fixture.py','observe.py'):
        run_path(str(OLD/f))['install'](src)
    ensure(stage.digest(fixture.read_bytes())==REF['fixture'] and
           stage.digest((src/'transition_test.go').read_bytes())==REF['test'],'fixture drift')
    run_path(str(HERE/'fixture.py'))['install'](src)
    prev['build_tests'](src,base['env'](),w/(name+'.test'))
    print('Собран тест адаптера и движка',name,flush=True)


if __name__=='__main__':
    action,name=sys.argv[1:]
    {'build':build,'tests':tests}[action](base['workspace'](),name)
