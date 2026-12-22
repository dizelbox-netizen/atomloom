"""Reproduce exit priority using real r807 cycles on an offline synthetic account."""
import json
from pathlib import Path
import runpy
import sys
import subprocess
import tempfile

HERE = Path(__file__).resolve().parent
base = runpy.run_path(str(HERE/'build.py'))
stage, co, prev, cancel, ensure = (base[k] for k in ('stage','co','prev','cancel','ensure'))


def candidate(src):
    subprocess.run(['git','apply','--whitespace=error','-'],input=(HERE/'priority.patch').read_bytes(),
                   cwd=src,check=True)


def install(w, name):
    ensure(name in ('probe','candidate'),'variant')
    root = w/name
    src = stage.stage(root)
    ensure(cancel['source_id'](prev['inventory'](src)) == stage.SOURCE,'source version')
    if name=='candidate':
        candidate(src)
        code=prev['compile_program'](src,base['env'](),w/'candidate.dashboard')
        ensure(code!=stage.BINARY,'missing change')
    else:
        code=stage.BINARY
    (root/'code').write_text(code)
    (root/'inventory').write_text(cancel['source_id'](prev['inventory'](src)))
    co['fixture'](src)
    fixture = src/'transition_fixture_test.go'
    data = fixture.read_text()
    # After the initial entry only the target M5 can match. Stop-only opens at 100.
    for before, after in [('bars.close > bars.open','bars.open < 99.95'),
                          ('position.age_seconds > 3600','bars.open > 100.005')]:
        ensure(data.count(before)==1,'fixture formula')
        data = data.replace(before,after)
    fixture.write_text(data)
    (src/'transition_test.go').write_bytes((HERE/'priority_test.go.in').read_bytes())
    prev['build_tests'](src,base['env'](),w/(name+'.test'))


def run(w, name, path, mode):
    ensure(name in ('probe','candidate'),'variant')
    phases=(('arm',) if mode=='restart' else ())+('signal','later','check')
    with tempfile.TemporaryDirectory(dir=w,prefix='account-') as d:
        account=Path(d)
        sealed={}
        results=[]
        for phase in phases:
            ensure(co['run_step'](w,account,name,phase,path,mode,(w/name/"code").read_text())==phase,'phase')
            for file,content in sealed.items():
                ensure(file.read_bytes()==content,'sealed segment changed')
            segment=account/('segment-'+phase)
            sealed.update({p:p.read_bytes() for p in segment.iterdir() if p.is_file()})
            ensure(segment/'events.jsonl' in sealed,'missing journal')
            results.append(json.loads((account/'result.json').read_text()))
        return results


def main(w, args):
    if args[0]=='build':
        install(w,args[1] if len(args)>1 else 'probe')
    elif args[0]=='case':
        print(run(w,*args[1:]))
    else:
        raise ValueError('command')


if __name__=='__main__':
    main(base['workspace'](),sys.argv[1:])
