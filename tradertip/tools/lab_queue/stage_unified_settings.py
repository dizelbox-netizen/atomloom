"""Rebuild the verified adaptive changes in private scratch space. No service operations."""
from pathlib import Path
import subprocess
import sys

sys.path.insert(0, str(Path(__file__).resolve().parents[2]))
from tools.lab_queue.stage_adaptive import BASE, ROOT, digest, identity, stage as prior, verify

PATCH = 'ab1a07d19b5d3065733197b948f563caf93454594f8a3489cadc0dff885e4146'
VERSION = '213a733b91888ce6563da08b1968672e6082f692ecff512bedb33dc85abbba2f'


def stage(base, work):
    patch = ROOT / 'docs/ui-audit/evidence/ozon-rebound-2026-12-17/interface/adaptive.patch'
    verify(digest(patch.read_bytes()) == PATCH, 'Изменился патч adaptive')
    src = prior(base, work.resolve())
    verify(identity(src) == '122779f9010a6a0a6d49e8652677c6414cf600d4d3637b02d9452b7ea6177124', 'Исходная сборка изменилась')
    subprocess.run(['git', 'apply', '--whitespace=error', str(patch)], cwd=src, check=True)
    verify(identity(src) == VERSION, 'Сборка отличается от проверенной')
    print('Verified unified settings', VERSION, flush=True)
    return src


if __name__ == '__main__':
    stage(BASE, Path(sys.argv[1]))
