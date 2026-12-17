"""Rebuild the verified entry_policy changes in private scratch space. No service operations."""
from pathlib import Path
import subprocess
import sys

sys.path.insert(0, str(Path(__file__).resolve().parents[2]))
from tools.lab_queue.stage_session_rebuy import BASE, ROOT, digest, identity, stage as prior, verify

PATCH = 'c7ccb333210fba943360a726a1d014bdd3841a0307cb14e909faf1dc6efb7a02'
VERSION = '362500e9ac82504299d2d7c3d14a38cb2156219c121035a985c06342c8370f8d'


def stage(base, work):
    patch = ROOT / 'docs/ui-audit/evidence/causal-entry-2026-12-17/entry_policy.patch'
    verify(digest(patch.read_bytes()) == PATCH, 'Изменился патч entry_policy')
    src = prior(base, work.resolve())
    verify(identity(src) == '1a061cd0307ead920cd4027ae8236801ce3600b6db320c724303f7986a9acfc8', 'Исходная сборка изменилась')
    subprocess.run(['git', 'apply', '--whitespace=error', str(patch)], cwd=src, check=True)
    verify(identity(src) == VERSION, 'Сборка отличается от проверенной')
    print('Verified entry_policy', VERSION, flush=True)
    return src


if __name__ == '__main__':
    stage(BASE, Path(sys.argv[1]))
