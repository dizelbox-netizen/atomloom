"""Rebuild the M5 candidate from verified sources, without a service restart."""
from pathlib import Path
import subprocess
import sys

sys.path.insert(0, str(Path(__file__).resolve().parents[2]))
from tools.lab_queue.stage_directions import BASE, ROOT, PACKED, digest, identity, stage as prior, verify

HERE = ROOT / 'docs/ui-audit/evidence/m5-queue-2026-12-17'
VERSION = '466f44e47c1a8df27fd74244c2e16f38867149a6586b657f3b98016f96deed73'
PATCH = '6bed3b36fb61d59462f9c9e15d936ade4e10a3c98a142e3d5644b609e3b03fd3'


def stage(base, work):
    work = work.resolve()
    verify(not work.is_relative_to(ROOT), 'Для сборки нужен отдельный временный каталог')
    src = prior(base, work)
    verify(identity(src) == PACKED, 'Нужна проверенная сборка r804')
    patch = HERE / 'm5.patch'
    verify(digest(patch.read_bytes()) == PATCH, 'Изменился патч M5')
    subprocess.run(['git', 'apply', '--whitespace=error', str(patch)], cwd=src, check=True)
    verify(identity(src) == VERSION, 'Исходники M5 не совпадают с проверенной версией')
    print('Verified M5 replay and formula diagnostics', VERSION)
    return src


if __name__ == '__main__':
    stage(BASE, Path(sys.argv[1]))
