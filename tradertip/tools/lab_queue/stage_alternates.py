"""Stage the phase cache alone or alongside progress reporting, outside TraderTip."""
from pathlib import Path
import subprocess
import sys

sys.path.insert(0, str(Path(__file__).resolve().parents[2]))
from tools.lab_queue.stage_progress import BASE, ROOT, digest, identity, stage as stage_progress, verify
from tools.lab_queue.stage_release import stage as stage_release

PATCH = 'c0af774517199c0fc89b039b1fb15e6b86fcb86cc9f5c96fbd4462b6757017d9'
CACHE_ONLY = '30595568c330f45b9232659862403463c5fe1ad7c1a78f6f11b8299a65dda809'
VERSION = '486420d0c1df4ebdb4b3d2770a8bfb2e4cf6ecc66896b7516b1f4fdfce8ac7a8'


def stage(base, work, cache_only=False):
    patch = ROOT / 'docs/ui-audit/evidence/m15-first-pass-2026-12-17/alternates.patch'
    verify(digest(patch.read_bytes()) == PATCH, 'Изменился патч кэша Лаборатории')
    src = (stage_release if cache_only else stage_progress)(base, work.resolve())
    subprocess.run(['git', 'apply', '--whitespace=error', str(patch)], cwd=src, check=True)
    expected = CACHE_ONLY if cache_only else VERSION
    verify(identity(src) == expected, 'Исходники не совпали с проверенной сборкой')
    print('Verified replay candidate', expected, flush=True)
    return src


if __name__ == '__main__':
    stage(BASE, Path(sys.argv[1]), sys.argv[2:] == ['--cache-only'])
