"""Use the reviewed release only. Do not read a live account."""
from pathlib import Path
import runpy
import shutil
import tempfile

HERE=Path(__file__).resolve().parent
q=runpy.run_path(str(HERE.parent/'protection_cancel/proof.py'))
prev,stage,ensure=(q[n] for n in ('prev','stage','ensure'))


def build(root,env,name):
    ensure(shutil.disk_usage(root).free>4.25*2**30,'reserve')
    src=root/'base'/'source'
    package='./internal/reconciliation'
    compile=prev['reader'].compile_offline
    compile(src,['vet','-p','2','-mod=readonly',package],env)
    binary=root/(name+'.test')
    compile(src,['test','-c','-race','-trimpath','-ldflags=-s -w','-p','2','-mod=readonly',
                 '-o',str(binary),package],env)
    return binary


def baseline(root,env):
    ensure(shutil.disk_usage(root).free>6*2**30,'reserve')
    src=stage.stage(root/'base')
    ensure(q['source_id'](prev['inventory'](src))==stage.SOURCE,'source')
    binary=build(root,env,'baseline')
    with tempfile.TemporaryDirectory(dir=root,prefix='original-') as d:
        log=prev['run_test'](binary,Path(d),'^Test',stage.BINARY,write=True)
    ensure(not Path(d).exists(),'baseline remains')
    return prev['passes'](log)

