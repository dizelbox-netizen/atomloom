"""Rebuild the verified session_rebuy changes in private scratch space. No service operations."""
from pathlib import Path
import subprocess
import sys

sys.path.insert(0, str(Path(__file__).resolve().parents[2]))
from tools.lab_queue.stage_priority import BASE, ROOT, digest, identity, stage as prior, verify

PATCH = '6ae6ed9c56fdda18aa386b0d4423ae411a764e97f40c27551ce2fff59381c756'
VERSION = '1a061cd0307ead920cd4027ae8236801ce3600b6db320c724303f7986a9acfc8'


def stage(base, work):
    patch = ROOT / 'docs/ui-audit/evidence/session-rebuy-2026-12-17/session_rebuy.patch'
    verify(digest(patch.read_bytes()) == PATCH, 'Изменился патч session_rebuy')
    src = prior(base, work.resolve())
    verify(identity(src) == 'ce0e28322fc9544c211c77a84f7671737aecd683b11ff7db11f28754a2f49798', 'Исходная сборка изменилась')
    subprocess.run(['git', 'apply', '--whitespace=error', str(patch)], cwd=src, check=True)
    verify(identity(src) == VERSION, 'Сборка отличается от проверенной')
    print('Verified session_rebuy', VERSION, flush=True)
    return src


if __name__ == '__main__':
    stage(BASE, Path(sys.argv[1]))
