"""Rebuild the verified adaptive changes in private scratch space. No service operations."""
from pathlib import Path
import subprocess
import sys

sys.path.insert(0, str(Path(__file__).resolve().parents[2]))
from tools.lab_queue.stage_entry_policy import BASE, ROOT, digest, identity, stage as prior, verify

PATCH = '91ed91d4f454d8b714fcb748a571ecfe25b1ed2f422bf517ae0e73de2656550a'
VERSION = '122779f9010a6a0a6d49e8652677c6414cf600d4d3637b02d9452b7ea6177124'


def stage(base, work):
    patch = ROOT / 'docs/ui-audit/evidence/ozon-rebound-2026-12-17/adaptive.patch'
    verify(digest(patch.read_bytes()) == PATCH, 'Изменился патч adaptive')
    src = prior(base, work.resolve())
    verify(identity(src) == '362500e9ac82504299d2d7c3d14a38cb2156219c121035a985c06342c8370f8d', 'Исходная сборка изменилась')
    subprocess.run(['git', 'apply', '--whitespace=error', str(patch)], cwd=src, check=True)
    verify(identity(src) == VERSION, 'Сборка отличается от проверенной')
    print('Verified adaptive', VERSION, flush=True)
    return src


if __name__ == '__main__':
    stage(BASE, Path(sys.argv[1]))
