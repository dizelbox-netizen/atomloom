"""Build a verified r807 outside the project. Use only synthetic local accounts."""
import os
from pathlib import Path
import runpy
import shutil
import sys

HERE=Path(__file__).resolve().parent
cancel=runpy.run_path(str(HERE.parent/'protection_cancel/proof.py'))
pending,co,prev,stage,ensure=(cancel[k] for k in ('p','co','prev','stage','ensure'))
DOC=HERE.parents[2]/'docs/ui-audit/evidence/protection-priority-2026-12-21'


def workspace():
    w=Path(os.environ['TT_BUILD_DIR']).resolve()
    ensure(w.parent.name.startswith('tt-build-') and Path(os.environ['GOCACHE'])==w/'cache'
           and Path(os.environ['GOTMPDIR'])==w/'go-tmp' and Path(os.environ['TMPDIR']).resolve()==w/'tmp'
           and not w.is_relative_to(stage.ROOT) and shutil.disk_usage(w).free>6*2**30,'private workspace')
    return w


def env():
    return dict(prev['reader'].audit.baseline.ENV,CGO_ENABLED='1',GOWORK='off',GOENV='off',
                GOAUTH='off',GOPROXY='off',GOTOOLCHAIN='local')


def base(w):
    src=stage.stage(w/'reader')
    ensure(cancel['source_id'](prev['inventory'](src))==stage.SOURCE,'source')
    ensure(prev['compile_program'](src,env(),w/'reader.dashboard')==stage.BINARY,'different r807')
    print('Подтверждён выпуск r807.',flush=True)
    co['fixture'](src)
    prev['build_tests'](src,env(),w/'reader.test')
    print('Готова проверка исходной версии.',flush=True)


if __name__=='__main__':
    base(workspace())
