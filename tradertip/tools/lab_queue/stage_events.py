"""Rebuild the exact rolling event count candidate in a new private directory. No service operations."""
from pathlib import Path
import subprocess
import sys

sys.path.insert(0, str(Path(__file__).resolve().parents[2]))
from tools.lab_queue.stage_priority import BASE, ROOT, digest, identity, stage as stage_priority, verify

PATCH = 'dc295b1fed28bc52b0b1e398e2bceca03fead582aa99a59043181741d9b2f3cb'
VERSION = 'd9222d469e14e93f4b077870c92fff5574ce5b7662047bb9c19f83795ed38c8d'


def stage(base, work):
    patch = ROOT / 'docs/ui-audit/evidence/rv5-kernel-2026-12-17/events.patch'
    verify(digest(patch.read_bytes()) == PATCH, 'Патч расчёта изменился')
    src = stage_priority(base, work.resolve())
    subprocess.run(['git', 'apply', '--whitespace=error', str(patch)], cwd=src, check=True)
    verify(identity(src) == VERSION, 'Сборка расчётчика отличается от проверенной')
    print('Verified replay candidate', VERSION, flush=True)
    return src


if __name__ == '__main__':
    stage(BASE, Path(sys.argv[1]))
