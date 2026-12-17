"""Rebuild the M5 prefix-validation candidate on top of M15. No service operations."""
from pathlib import Path
import subprocess
import sys

sys.path.insert(0, str(Path(__file__).resolve().parents[2]))
from tools.lab_queue.stage_dense import BASE, ROOT, VERSION as DENSE, digest, identity, stage as prior, verify

HERE = ROOT / 'docs/ui-audit/evidence/packed-ledger-2026-12-17'
VERSION = 'bc7dfbddf7d165639f15483f2ee7559d08b5e4ed79a1103e345cb612a19a99fb'
PATCH = 'd6a301e385e1edb8d218ddf315091c2d98fa7c36e9fa20937ec1f67a32c61b40'


def apply_to_private_copy(src):
    src = src.resolve()
    verify(not src.is_relative_to(ROOT) and identity(src) == DENSE, 'Нужна отдельная проверенная копия M15')
    patch = HERE / 'prefixes.patch'
    verify(digest(patch.read_bytes()) == PATCH, 'Изменился патч проверки свечей M5')
    subprocess.run(['git', 'apply', '--whitespace=error', str(patch)], cwd=src, check=True)
    verify(identity(src) == VERSION, 'Исходники не совпадают с проверенной версией')
    return src


def stage(base, work):
    return apply_to_private_copy(prior(base, work.resolve()))


if __name__ == '__main__':
    stage(BASE, Path(sys.argv[1]))
    print('Verified M15 and M5 candidate', VERSION)
