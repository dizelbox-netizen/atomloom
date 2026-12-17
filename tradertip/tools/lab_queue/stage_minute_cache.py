"""Rebuild the verified minute_cache changes in private scratch space. No service operations."""
from pathlib import Path
import subprocess
import sys

sys.path.insert(0, str(Path(__file__).resolve().parents[2]))
from tools.lab_queue.stage_buffer import BASE, ROOT, digest, identity, stage as prior, verify

PATCH = 'fc7b63f685397bf205ce1cf6364af53acad7b1a9ae77fd8d1b476b6203faead1'
VERSION = '37dea4afc5c6d4c97e0b0c07fc8cd5f0fd054a4965ba3a455e2d3def429c4f70'


def stage(base, work):
    patch = ROOT / 'docs/ui-audit/evidence/minute-cache-2026-12-17/minute_cache.patch'
    verify(digest(patch.read_bytes()) == PATCH, 'Изменился патч minute_cache')
    src = prior(base, work.resolve())
    verify(identity(src) == '756eeeeaeb654abc9ffb14df49dd9d734c72ac8417092d3be51cf94575390691', 'Исходная сборка изменилась')
    subprocess.run(['git', 'apply', '--whitespace=error', str(patch)], cwd=src, check=True)
    verify(identity(src) == VERSION, 'Сборка отличается от проверенной')
    print('Verified minute_cache', VERSION, flush=True)
    return src


if __name__ == '__main__':
    stage(BASE, Path(sys.argv[1]))
