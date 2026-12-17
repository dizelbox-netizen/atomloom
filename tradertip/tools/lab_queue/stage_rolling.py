"""Build the accelerated historical evaluator from the verified r796 archive."""
import json
from pathlib import Path
import subprocess
import sys

sys.path.insert(0, str(Path(__file__).resolve().parents[2]))
from tools.lab_warmup.stage_by_ticker import BASE, ROOT, RESULT, digest, verify, stage as stage_796

HERE = ROOT / 'docs/ui-audit/evidence/rolling-replay-2026-12-17'
PATCH = 'f63776a45973c9bced03efbb966992e12849cae05143bde166dac2939b006666'
VERSION = '082a7a3496af311ebcb0bfe109d7f71450c061c03985f9b023caa1101b99def2'


def identity(source):
    files = {str(p.relative_to(source)): digest(p.read_bytes())
             for p in source.rglob('*') if p.is_file()}
    return digest((json.dumps(files, sort_keys=True, indent=2) + '\n').encode())


def stage(base, work):
    work = work.resolve()
    verify(not work.is_relative_to(ROOT) and work.is_dir() and not any(work.iterdir()),
           'Нужен новый пустой каталог вне проекта')
    patch = HERE / 'r796-rolling.patch'
    verify(digest(patch.read_bytes()) == PATCH, 'Патч расчёта изменился')
    source = stage_796(base, work)
    verify(identity(source) == RESULT, 'Исходники отличаются от r796')
    subprocess.run(['git', 'apply', '--whitespace=error', str(patch)], cwd=source, check=True)
    verify(identity(source) == VERSION, 'Состав расчётчика изменился')
    print('Verified rolling replay', VERSION, flush=True)
    return source


if __name__ == '__main__':
    stage(BASE, Path(sys.argv[1]))
