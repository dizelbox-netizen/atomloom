"""Stage the M15 window evaluator on a verified r805 source tree. No service operations."""
from pathlib import Path
import subprocess
import sys

sys.path.insert(0, str(Path(__file__).resolve().parents[2]))
from tools.lab_queue.stage_m5 import BASE, ROOT, VERSION as BASE_VERSION, digest, identity, stage as prior, verify

HERE = ROOT / 'docs/ui-audit/evidence/rv-mixed-2026-12-17'
VERSION = 'fd3331c7e2d125f7dfc96215a33fc3533f81490100cb849da3a6fa4fa034b386'
PATCH = 'd96913655ec770880ef063dff9236ef897052f11af1e215010b57f6b2953a172'


def apply_to_private_copy(src):
    src = src.resolve()
    verify(not src.is_relative_to(ROOT), 'Нужна отдельная копия исходников вне проекта')
    verify(identity(src) == BASE_VERSION, 'Исходники не совпадают с r805')
    patch = HERE / 'dense.patch'
    verify(digest(patch.read_bytes()) == PATCH, 'Изменился патч расчёта M15')
    subprocess.run(['git', 'apply', '--whitespace=error', str(patch)], cwd=src, check=True)
    verify(identity(src) == VERSION, 'Сборка не совпадает с проверенной версией M15')
    return src


def stage(base, work):
    work = work.resolve()
    verify(not work.is_relative_to(ROOT) and work.is_dir() and not any(work.iterdir()),
           'Для сборки нужен пустой временный каталог вне проекта')
    return apply_to_private_copy(prior(base, work))


if __name__ == '__main__':
    stage(BASE, Path(sys.argv[1]))
    print('Verified dense M15 windows', VERSION)
