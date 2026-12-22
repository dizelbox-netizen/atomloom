"""Reproduce the dashboard candidate in a new private directory. No service calls."""
import argparse
import json
from pathlib import Path
import subprocess
import sys
import tarfile

ROOT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(ROOT))
from tools.lab_queue.stage_m5 import VERSION, digest, identity, verify

BUNDLE = Path(__file__).resolve().parent / 'readiness'
RELEASE = ROOT / 'data/sandbox-tests/SFB1/pilot-20261118/dashboard-release'
PATCH = 'ecdb21141585b35b6ea97edc64371b2c067da50a7113e7caf98baa2676541cae'
RESULT = 'b4bd66e61a2751e0806bd372526c8487fd4f893da8fef03d6713c71d29403504'
TEST = '40512bce7a1e44b96c63a20fccdc4034ad3ab73990ba4b3581412b348394a3a4'
TEST_RESULT = '62b715f0c1a13b252c6a6382771af7e2dbb301932ae78dc4cb3bb8e615b46274'


def restore(work):
    manifest = (RELEASE / 'dashboard-r805-source-files.json').read_bytes()
    verify(digest(manifest) == VERSION, 'Не совпадает манифест r805')
    files = json.loads(manifest)
    with tarfile.open(RELEASE / 'dashboard-r805-source.tar.gz', 'r:gz') as archive:
        for member in archive:
            if member.name not in files:
                continue
            path = Path(member.name)
            verify(member.isfile() and not path.is_absolute() and
                   not any(x.startswith('.') for x in path.parts), 'Некорректный путь в архиве')
            data = archive.extractfile(member).read()
            verify(digest(data) == files.pop(member.name), 'Архив отличается от манифеста')
            target = work / path
            target.parent.mkdir(exist_ok=True, parents=True)
            with target.open('xb') as fh:
                fh.write(data)
    verify(not files and identity(work) == VERSION, 'Исходники не совпадают с r805')


def stage(work, tests=False):
    work = work.resolve()
    verify(not work.is_relative_to(ROOT) and work.is_dir() and not any(work.iterdir())
           and not work.stat().st_mode & 0o077, 'Нужен пустой личный каталог вне проекта с правами 0700')
    patch = (BUNDLE / 'readiness.patch').read_bytes()
    verify(digest(patch) == PATCH, 'Изменился патч панели')
    restore(work)
    subprocess.run(['git', 'apply', '--whitespace=error', '-'], cwd=work, input=patch, check=True)
    verify(identity(work) == RESULT, 'Изменения панели отличаются от проверенных')
    for js in ('cycle_decision', 'research', 'execution_overview'):
        subprocess.run(['node', '--check', f'webui/assets/{js}.js'], cwd=work, check=True)
    if tests:
        fixture = (BUNDLE / 'entry_readiness_test.go.in').read_bytes()
        verify(digest(fixture) == TEST, 'Изменились тесты панели')
        (work / 'entry_readiness_test.go').write_bytes(fixture)
        verify(identity(work) == TEST_RESULT, 'Не совпадает тестовая сборка')
    return work


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('work', type=Path)
    parser.add_argument('--tests', action='store_true')
    args = parser.parse_args()
    print(identity(stage(args.work, args.tests)))
