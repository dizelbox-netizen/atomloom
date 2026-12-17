"""Reconstruct the phase-aware replay-cache candidate with a distinct implementation ID."""
from pathlib import Path
import subprocess
import sys

sys.path.insert(0, str(Path(__file__).resolve().parents[2]))
from tools.lab_queue.stage_tree import BASE, ROOT, digest, identity, stage as stage_tree, verify

HERE = ROOT/'docs/ui-audit/evidence/rv-cache-2026-12-17'
PATCH = 'da49d170630515b49c9ed674c29528130dc38a4d197081c405b1df40c648ea01'
VERSION = '490130e6ec303073c139d4365a2ead5f6342f3d3088cc19eda7d436e87a61c38'


def stage(base, work):
    patch = HERE/'phase.patch'
    verify(digest(patch.read_bytes()) == PATCH, 'Изменились правила повторного использования результатов по фазам')
    source = stage_tree(base, work.resolve())
    subprocess.run(['git','apply','--whitespace=error',str(patch)], cwd=source, check=True)
    verify(identity(source) == VERSION, 'Состав расчётчика изменился')
    print('Verified phase replay', VERSION, flush=True)
    return source


if __name__ == '__main__':
    stage(BASE,Path(sys.argv[1]))
