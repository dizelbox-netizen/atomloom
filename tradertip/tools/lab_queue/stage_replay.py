"""Собрать и проверить экспериментальную версию Лаборатории без замены рабочего процесса."""
import argparse
import json
from pathlib import Path
import subprocess
import sys

sys.path.insert(0, str(Path(__file__).resolve().parents[2]))
from tools.clean_build import workspace
from tools.lab_terminal.stage import BASE, ROOT, digest, verify, stage as previous


PROOF = ROOT / 'docs/ui-audit/evidence/portfolio-resume-2026-12-16'
PATCH = '7b93020845ab5bbd0ab8a7fad66068f760155e5fdb1d2ddc16fee962e95c0097'
MANIFEST = 'ce862af95c4cb0c0b5e157d6a649d132e196348ba5b1bf78bebc29a805d832b8'


def stage(base, work):
    work = work.resolve()
    verify(not work.is_relative_to(ROOT) and not any(work.iterdir()), 'Нужен новый пустой каталог вне проекта')
    patch = PROOF / 'r794-replay.patch'
    verify(digest(patch.read_bytes()) == PATCH, 'Изменены файлы эксперимента')
    source = previous(base, work)
    subprocess.run(['git','apply','--whitespace=error', str(patch)], cwd=source, check=True)
    files = {str(p.relative_to(source)):digest(p.read_bytes())
             for p in source.rglob('*') if p.is_file() and all(not x.startswith('.') for x in p.relative_to(source).parts)}
    result = (json.dumps(files, sort_keys=True, indent=2) + '\n').encode()
    verify(digest(result) == MANIFEST, 'Расхождение исходников')
    print('Verified', MANIFEST, flush=True)
    return source


def check_source(source):
    with workspace() as env:
        env.update(GOWORK='off', GOENV='off', GOPROXY='off', GOMAXPROCS='2')
        subprocess.run(['node', '--check', 'webui/assets/research_queue.js'], cwd=source, env=env, check=True)
        subprocess.run(['go', 'test', '-mod=readonly', '-count=1', '-race', '-run',
                        '^TestReplaySumBlocks', './internal/strategyformula'], cwd=source, env=env, check=True)


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('work', type=Path)
    args = parser.parse_args()
    src = stage(BASE, args.work)
    check_source(src)
