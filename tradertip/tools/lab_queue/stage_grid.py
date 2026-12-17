"""Stage experimental Lab optimizations in private scratch only. Never install or migrate."""
from pathlib import Path
import subprocess
import sys

sys.path.insert(0, str(Path(__file__).resolve().parents[2]))
from tools.lab_queue.stage_directions import BASE, ROOT, PACKED, digest, identity, stage as prior, verify

HERE = ROOT / 'docs/ui-audit/evidence/chart-storage-2026-12-17'
WINDOWS = 'a485d04b255d08721d921ffa466b4898ec5cceba8d3a4aa53cb6c09efc6870a5'
VERSION = '17ad3903fdf9b87bf5f92012bea9515d89e3e8bdf6009c398251120e0ced9cce'


def apply(src, grids=True):
    verify(identity(src) == PACKED, 'Нужны проверенные исходники r804')
    for name, expected, version in [
        ('windows', '0e4487482e447a2db29c243b454f133cf8d66106db5752f8a1a1c6becdfe9b3e', WINDOWS),
        ('grids', 'eb5207863cf219c4b9e4e30297a7aa95270e4b2dd8eb452dfa26517deaa00cf6', VERSION),
    ]:
        if name == 'grids' and not grids:
            break
        path = HERE / (name + '.patch')
        verify(digest(path.read_bytes()) == expected, 'Патч отличается от проверенного')
        subprocess.run(['git', 'apply', '--whitespace=error', str(path)], cwd=src, check=True)
        verify(identity(src) == version, 'Контрольная сумма исходников не совпала')
        print('Verified', name, version)
    return src


def stage(base, work):
    return apply(prior(base, work.resolve()))


if __name__ == '__main__':
    stage(BASE, Path(sys.argv[1]))
