"""Rebuild the binary mask candidate in a new private directory. No service operations."""
from pathlib import Path
import subprocess
import sys

sys.path.insert(0, str(Path(__file__).resolve().parents[2]))
from tools.lab_queue.stage_priority import BASE, ROOT, digest, identity, stage as stage_priority, verify

PATCH = 'b865607b34dc561c369c943aa776ac8bacc5318024cbe1df4c2aca07a1798093'
VERSION = '7011aa40e02274871ae59ea50eb92d9c5b509c22e23104f3b1c74933d5b6ae69'


def stage(base, work):
    patch = ROOT / 'docs/ui-audit/evidence/throughput-2026-12-17/mask.patch'
    verify(digest(patch.read_bytes()) == PATCH, 'Патч расчёта изменился')
    src = stage_priority(base, work.resolve())
    subprocess.run(['git', 'apply', '--whitespace=error', str(patch)], cwd=src, check=True)
    verify(identity(src) == VERSION, 'Сборка расчётчика отличается от проверенной')
    print('Verified replay candidate', VERSION, flush=True)
    return src


if __name__ == '__main__':
    stage(BASE, Path(sys.argv[1]))
