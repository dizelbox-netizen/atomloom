"""Build forward and rollback candidates from the same verified release."""
from pathlib import Path
import runpy
import shutil
import subprocess
import tempfile

HERE = Path(__file__).resolve().parent
h = runpy.run_path(str(HERE.parent/'protection_checkpoint/proof.py'))
q, prev, stage, ensure = (h[k] for k in ('q','prev','stage','ensure'))
old = q['p']['versions']()


def prepare(root, name):
    controls = 'protection_controls/controls.patch'
    rollback = ('protection_settlement/rebuy.patch', 'protection_restart/activation.patch', controls)
    main = q['co']['candidate']['PATCHES'] + (controls, 'protection_profile/profile.patch')
    base = 'forward' if name == 'forward' else 'rollback'
    src = stage.stage(root/name)
    def apply(data):
        subprocess.run(['git','apply','--whitespace=error','-'],cwd=src,input=data,check=True)
    for rel in main if base=='forward' else rollback:
        apply((HERE.parent/rel).read_bytes())
    def identity():
        return q['source_id'](prev['inventory'](src))
    ensure(identity()==old[base][0],'base source identity')
    if name!='legacy':
        apply(stage.checked(q['HERE']/'progress.patch',q['PATCH']))
        if name=='forward':
            ensure(identity()==q['versions']()['recover'][0],'progress source')
        apply(stage.checked(h['HERE']/'early.patch',h['PATCH']))
    return src, identity()


def build(root, env):
    ensure(shutil.disk_usage(root).free>6*2**30,'disk reserve')
    result = {}
    for name in ('legacy','forward','rollback'):
        ensure(shutil.disk_usage(root).free>4.5*2**30,'disk reserve')
        src, identity = prepare(root,name)
        code = prev['compile_program'](src,env,root/(name+'.dashboard'))
        if name=='legacy':
            ensure(code==old['rollback'][1],'legacy program')
        result[name] = dict(source=identity,program=code)
        print('Собрана версия',name,flush=True)
        if name=='legacy':
            (src/'handoff_test.go').write_bytes((HERE/'legacy_test.go.in').read_bytes())
            prev['build_tests'](src,env,root/'legacy.test')
    return result
