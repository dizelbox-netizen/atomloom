"""Run the unchanged portfolio and check both historical fingerprints in a disposable workspace."""
from pathlib import Path
import os
import runpy

HERE = Path(__file__).resolve().parent
capture = runpy.run_path(str(HERE.parent/'protection_fixed/capture.py'))
study, trial, ap, compiler = (capture[k] for k in ('study', 'trial', 'ap', 'compiler'))
ensure = study.ensure
DOC = study.EV / 'protection-before-2026-12-21'


def workspace():
    root = Path(os.environ['TT_BUILD_DIR']).resolve()
    ensure(root.parent.name.startswith('tt-build-') and root/'cache' == Path(os.environ['GOCACHE'])
           and root/'tmp' == Path(os.environ['TMPDIR']).resolve() and root/'go-tmp' == Path(os.environ['GOTMPDIR'])
           and not root.is_relative_to(study.ROOT), 'private build required')
    return root


if __name__ == '__main__':
    capture['baseline'](workspace())
