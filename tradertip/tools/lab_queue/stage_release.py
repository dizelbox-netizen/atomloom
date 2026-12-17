"""Reconstruct the r797 candidate outside the repository, without running TraderTip."""
from pathlib import Path
import subprocess
import sys

sys.path.insert(0, str(Path(__file__).resolve().parents[2]))
from tools.lab_queue.stage_entries import BASE, ROOT, digest, identity, stage as stage_entries, verify

PATCH = '451af1612a47b72a015c4c55fb5e088672657e2f1467627d6ee6bec764f9fe24'
VERSION = '98407dc9c465cf5b8fc473daa55a2b016dd38faec4b81b1d94755b1bcbf66d6e'


def stage(base, work):
    patch = ROOT/'docs/ui-audit/evidence/rv-cache-2026-12-17/steps.patch'
    verify(digest(patch.read_bytes()) == PATCH, 'Изменился патч текущего шага Лаборатории')
    source = stage_entries(base, work.resolve())
    subprocess.run(['git', 'apply', '--whitespace=error', str(patch)], cwd=source, check=True)
    verify(identity(source) == VERSION, 'Исходники не совпали с проверенным кандидатом')
    print('Verified queue candidate', VERSION, flush=True)
    return source


if __name__ == '__main__':
    stage(BASE, Path(sys.argv[1]))
