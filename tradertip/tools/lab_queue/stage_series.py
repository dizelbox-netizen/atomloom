"""Rebuild the offline formula and archive candidate in a new private directory. No service operations."""
from pathlib import Path
import subprocess
import sys

sys.path.insert(0, str(Path(__file__).resolve().parents[2]))
from tools.lab_queue.stage_priority import BASE, ROOT, digest, identity, stage as stage_priority, verify

PATCH = '98849efed4270c2b2a93d469c36b34434bb25e63a0614c15cbcbcb62b7b48c9b'
VERSION = '040e8d4610de30bc24a6b8e92cf252be01c1e4de174b2b86b2d95fe59272ca81'


def stage(base, work):
    patch = ROOT / 'docs/ui-audit/evidence/worker-series-2026-12-17/series.patch'
    verify(digest(patch.read_bytes()) == PATCH, 'Патч расчёта изменился')
    src = stage_priority(base, work.resolve())
    subprocess.run(['git', 'apply', '--whitespace=error', str(patch)], cwd=src, check=True)
    verify(identity(src) == VERSION, 'Сборка расчётчика отличается от проверенной')
    print('Verified replay candidate', VERSION, flush=True)
    return src


if __name__ == '__main__':
    stage(BASE, Path(sys.argv[1]))
