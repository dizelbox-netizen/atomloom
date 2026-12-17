"""Build the audited portfolio replay source in scratch space, without touching a service."""
from pathlib import Path
import subprocess
import sys

sys.path.insert(0, str(Path(__file__).resolve().parents[2]))
from tools.lab_queue.stage_entry_policy import BASE, ROOT, VERSION as PARENT, digest, identity, stage as prior, verify

PATCH = '390e71a6a0e4692c813d6d4bae5797c36bfce6dc8f944216aa206d506e038bab'
VERSION = '362cd06c226cb9660ed66b3843e0e50772f9015d598045c65a6cf267a00d7292'


def stage(base, work):
    patch = ROOT / 'docs/ui-audit/evidence/portfolio-runtime-2026-12-17/portfolio_suffix.patch'
    verify(digest(patch.read_bytes()) == PATCH, 'Изменился патч кэша портфеля')
    verify(PARENT == '362500e9ac82504299d2d7c3d14a38cb2156219c121035a985c06342c8370f8d',
           'Проверка относится к другой версии TraderTip')
    src = prior(base, work.resolve())
    verify(identity(src) == PARENT, 'Исходная сборка изменилась')
    subprocess.run(['git', 'apply', '--whitespace=error', str(patch)], cwd=src, check=True)
    verify(identity(src) == VERSION, 'Сборка отличается от проверенной')
    print('Verified portfolio_suffix', VERSION, flush=True)
    return src


if __name__ == '__main__':
    stage(BASE, Path(sys.argv[1]))
