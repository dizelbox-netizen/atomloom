"""Rebuild the tested Lab scheduler in a new private directory. No service operations."""
from pathlib import Path
import subprocess
import sys

sys.path.insert(0, str(Path(__file__).resolve().parents[2]))
from tools.lab_queue.stage_alternates import BASE, ROOT, digest, identity, stage as stage_alternates, verify

PATCH = 'e35bbe47a8860d6373c96c360bdc641fc125c832c89b05fc76272991540bfa2e'
VERSION = 'ce0e28322fc9544c211c77a84f7671737aecd683b11ff7db11f28754a2f49798'


def stage(base, work):
    patch = ROOT / 'docs/ui-audit/evidence/vol-recovery-2026-12-17/priority.patch'
    verify(digest(patch.read_bytes()) == PATCH, 'Патч приоритета изменился')
    src = stage_alternates(base, work.resolve())
    subprocess.run(['git', 'apply', '--whitespace=error', str(patch)], cwd=src, check=True)
    verify(identity(src) == VERSION, 'Сборка очереди отличается от проверенной')
    print('Verified scheduler', VERSION, flush=True)
    return src


if __name__ == '__main__':
    stage(BASE, Path(sys.argv[1]))
